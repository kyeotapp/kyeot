package hermesbridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

var choiceLabels = map[string]string{
	"once":   "한 번 허용",
	"always": "항상 허용",
	"deny":   "거절",
}

type approval struct {
	requestID  string
	choices    map[string]string // button label → Hermes choice
	clarify    bool              // clarify question (choices); answered via /clarify
	generation json.RawMessage
	msg        protocol.AgentMessage // resent on reconnect if it could not be sent while disconnected
	delivered  bool
	hermesEnd  time.Time   // when Hermes stops waiting; a re-offer after a failed delivery keeps it
	timer      *time.Timer // closes it on the deck before hermesEnd
}

// stopTimer ends the deck close timer of an approval that was answered or withdrawn.
func (ap approval) stopTimer() {
	if ap.timer != nil {
		ap.timer.Stop()
	}
}

const expiredAnswer = "답할 시간이 지나 이 확인 요청은 닫혔어요. 다시 하려면 말로 요청해 주세요. / The time to answer ran out, so this request closed. Please ask again."

const undeliveredAnswer = "답을 Hermes 에 전달하지 못했고, 다시 물을 시간도 남지 않아 이 확인 요청을 닫았어요. 필요하면 다시 부탁해 주세요. / Your answer could not reach Hermes and there was no time left to ask again, so this request closed. Please ask again."

const zeroWaitApproval = "Hermes 설정 approvals.timeout 이 0 이라 Hermes 가 이 확인 요청을 바로 거절로 처리했어요. 답을 받으려면 그 값을 늘려 주세요. / Hermes's approvals.timeout is 0, so Hermes treated this request as denied at once. Raise it to answer requests."

const restartedApproval = "연결이 다시 시작되면서 이 확인 요청이 끊겼어요. 같은 일을 다시 맡겨 주세요. / The connection restarted, so this request was lost. Please ask again."

func (b *Bridge) answer(ctx context.Context, task, id, label string) {
	b.mu.Lock()
	r := b.runs[task]
	var ap approval
	ok := false
	late := false
	if r != nil {
		ap, ok = r.approvals[id]
		if !ok {
			ap, late = r.expired[id]
			delete(r.expired, id)
		}
	}
	_, justEnded := b.ended[task]
	b.mu.Unlock()
	if late && time.Now().Before(ap.hermesEnd) { // answered as the deck closed it; Hermes still waits
		ok = true
	} else if late {
		b.send(protocol.AgentMessage{Type: "message", Task: task, Text: expiredAnswer})
		return
	}
	ap.stopTimer()
	if !ok {
		log.Printf("unknown approval %s/%s", task, id)
		if r == nil && !justEnded { // restart made us forget that run; the answer cannot reach Hermes, so close the task rather than leave it running
			b.fail(task, restartedApproval)
		}
		return
	}
	var err error
	if ap.clarify {
		err = b.hermes.clarify(ctx, r.id, ap.requestID, ap.generation, label)
	} else {
		choice := ap.choices[label]
		if choice == "" {
			choice = "deny"
		}
		err = b.hermes.approve(ctx, r.id, choice, ap.requestID, ap.generation)
	}
	b.mu.Lock()
	delete(r.approvals, id)
	b.mu.Unlock()
	var se *statusError
	switch {
	case err == nil:
		b.publishStatus()
	case errors.As(err, &se) && se.code == http.StatusConflict && strings.Contains(se.body, "approval_not_pending"):
		b.send(protocol.AgentMessage{Type: "message", Task: task, Text: "이 확인 요청은 이미 처리됐거나 승인 시간이 지났어요. 다시 하려면 말로 요청해 주세요."})
		b.publishStatus()
	case se == nil || se.code >= 500: // network or Hermes hiccup: ask again
		log.Printf("approval %s/%s: %v", task, id, err)
		if !ap.hermesEnd.IsZero() && time.Until(ap.hermesEnd) <= expireEarly { // too late to ask again before Hermes gives up
			b.send(protocol.AgentMessage{Type: "message", Task: task, Text: undeliveredAnswer})
			b.publishStatus()
			return
		}
		b.send(protocol.AgentMessage{Type: "message", Task: task, Text: "승인을 잠시 전달하지 못했어요. 다시 골라 주세요."})
		ap.delivered = false
		b.offerApproval(ctx, task, r, ap, ap.msg)
	case strings.Contains(se.body, "stale_generation"):
		b.closeRun(ctx, task, r, "이 확인 요청은 이미 지나간 실행의 것이라 전달하지 못했어요. 작업을 멈췄으니 다시 말로 요청해 주세요.")
	default: // Hermes will never take this answer; stop rather than leave the task waiting forever
		b.closeRun(ctx, task, r, "승인을 전달하지 못해 작업을 멈췄어요. 다시 말로 요청해 주세요. ("+err.Error()+")")
	}
}

// closeRun stops a run whose approval cannot be delivered and ends the task as failed.
func (b *Bridge) closeRun(ctx context.Context, task string, r *run, text string) {
	b.mu.Lock()
	if b.runs[task] != r { // the run already ended and reported its own end
		b.mu.Unlock()
		b.send(protocol.AgentMessage{Type: "message", Task: task, Text: "이 확인 요청은 이미 끝난 실행의 것이라 전달하지 못했어요."})
		return
	}
	r.closed = true
	b.mu.Unlock()
	b.fail(task, text) // before the run leaves b.runs: an idle status first would close the task as done
	b.mu.Lock()
	if b.runs[task] == r {
		delete(b.runs, task)
		delete(b.asks, task)
	}
	if b.ended == nil {
		b.ended = map[string]time.Time{}
	}
	b.ended[task] = time.Now()
	b.mu.Unlock()
	b.denyPending(ctx, task, r)
	if err := b.hermes.stop(ctx, r.id); err != nil {
		log.Printf("stop %s: %v", r.id, err)
	}
	b.publishStatus()
}

// supersedeIfWaiting marks the run as taken over when it waits on an approval, before anything can end it.
func (b *Bridge) supersedeIfWaiting(r *run) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, ap := range r.approvals {
		if !ap.clarify {
			r.superseded = true
			return true
		}
	}
	for _, ap := range r.expired { // closed on the deck, Hermes still waits on it
		if !ap.clarify && time.Now().Before(ap.hermesEnd) {
			r.superseded = true
			return true
		}
	}
	return false
}

// denyPending answers deny to the run's open approvals (not clarify questions) so Hermes is not left waiting, and tells
// the deck they are closed; reports whether there were any.
func (b *Bridge) denyPending(ctx context.Context, task string, r *run) bool {
	b.mu.Lock()
	var pending []approval
	var ids []string
	for id, ap := range r.approvals {
		if !ap.clarify {
			ap.stopTimer()
			pending = append(pending, ap)
			ids = append(ids, id)
			delete(r.approvals, id)
		}
	}
	for id, ap := range r.expired { // already closed on the deck; Hermes still needs the deny
		if !ap.clarify && time.Now().Before(ap.hermesEnd) {
			pending = append(pending, ap)
		}
		delete(r.expired, id)
	}
	b.mu.Unlock()
	for _, id := range ids { // before the deny: the run may end on it, and the stop right after must not wait on the deck
		b.send(protocol.AgentMessage{Type: "approval.closed", Task: task, ID: id, Reason: protocol.ApprovalWithdrawn})
	}
	for _, ap := range pending {
		if err := b.hermes.approve(ctx, r.id, "deny", ap.requestID, ap.generation); err != nil {
			log.Printf("deny %s: %v", r.id, err)
		}
	}
	return len(pending) > 0
}

func (b *Bridge) requestApproval(ctx context.Context, task string, r *run, ev hermesEvent, said string) {
	choices := ev.Choices
	if len(choices) == 0 {
		choices = []string{"once", "deny"}
	}
	ap := approval{requestID: ev.requestID(), generation: ev.Generation, choices: map[string]string{}}
	var labels []string
	scopes := map[string]string{}
	for _, c := range choices {
		if c == "session" && len(choices) > 1 { // per run in Hermes 0.22.4, so it reads like "once"; users never picked it
			continue
		}
		label := firstNonEmpty(choiceLabels[c], c)
		ap.choices[label] = c
		labels = append(labels, label)
		if n := scopeNotes[c]; n != "" {
			scopes[label] = n
		}
	}
	kinds := ev.PatternKeys
	if len(kinds) == 0 && ev.PatternKey != "" {
		kinds = []string{ev.PatternKey}
	}

	question := firstNonEmpty(ev.Desc, "승인이 필요합니다")
	if ev.Command != "" {
		question += "\n" + ev.Command
	}
	b.mu.Lock()
	ask := b.asks[task]
	b.mu.Unlock()
	b.offerApproval(ctx, task, r, ap, protocol.AgentMessage{Type: "approval", Task: task, Question: question, Options: labels,
		Context: approvalContext(said, ask), Request: clip(firstLine(ask), 200), Impact: approvalImpact(kinds, ev.Desc, ev.Command), Scopes: scopes,
		Effect: approvalEffect(kinds, ev.Desc, ev.Command), Why: approvalWhy(kinds, ev.Desc)})
}

// offerApproval attaches the approval to its run and sends it; if disconnected, attach resends it on reconnect.
// A run that was replaced or closed offers nothing: its answer would reach the wrong run.
func (b *Bridge) offerApproval(ctx context.Context, task string, r *run, ap approval, msg protocol.AgentMessage) {
	b.mu.Lock()
	if r.superseded || r.closed || b.runs[task] != r {
		b.mu.Unlock()
		log.Printf("approval from replaced run %s denied", r.id)
		if !ap.clarify { // nobody will answer it; keep Hermes from holding the session
			go b.hermes.approve(ctx, r.id, "deny", ap.requestID, ap.generation)
		}
		return
	}
	closeIn, hermesIn := b.waitLimits(ap.clarify)
	if hermesIn == 0 { // Hermes already gave up; a card would only take answers it refuses
		b.mu.Unlock()
		b.send(protocol.AgentMessage{Type: "message", Task: task, Text: zeroWaitApproval})
		return
	}
	b.approval++
	msg.ID = fmt.Sprintf("ap-%s-%d", b.apPrefix, b.approval)
	ap.msg = msg
	if hermesIn < 0 { // Hermes waits without limit
	} else if ap.hermesEnd.IsZero() {
		ap.hermesEnd = time.Now().Add(hermesIn)
	} else { // re-offered after a failed delivery: Hermes has been waiting since the first offer
		closeIn = time.Until(ap.hermesEnd) - (hermesIn - closeIn)
	}
	id := msg.ID
	if hermesIn >= 0 {
		ap.timer = time.AfterFunc(max(closeIn, 0), func() { b.expire(task, r, id) })
	}
	r.approvals[msg.ID] = ap
	b.mu.Unlock()
	if b.send(msg) {
		b.mu.Lock()
		if cur, ok := r.approvals[msg.ID]; ok {
			cur.delivered = true
			r.approvals[msg.ID] = cur
		}
		b.mu.Unlock()
	}
	b.publishStatus()
}

// expireEarly closes an approval on the deck this long before Hermes gives up on it, so no answer lands after Hermes stopped waiting.
const expireEarly = 5 * time.Second

// waitLimits gives how long the deck keeps an approval open and how long Hermes waits on it; the deck closes expireEarly
// before Hermes, or halfway when Hermes waits 10 seconds or less. Values are read as Hermes reads them; -1 means no limit.
// Hermes 0.22.4 tools/approval_context.py _get_approval_timeout, tools/clarify_gateway.py resolve_clarify_timeout.
func (b *Bridge) waitLimits(clarify bool) (closeIn, hermesIn time.Duration) {
	if override := map[bool]time.Duration{false: b.cfg.ApprovalWait, true: b.cfg.ClarifyWait}[clarify]; override > 0 {
		return override, override + expireEarly
	}
	path := filepath.Join(b.cfg.HermesHome, "config.yaml")
	if clarify { // clarify.timeout if set (even unreadable), else agent.clarify_timeout; unreadable 3600, <= 0 no limit
		secs := 3600
		if n, ok := hermesInt(firstNonEmpty(yamlScalar(path, "clarify", "timeout"), yamlScalar(path, "agent", "clarify_timeout"))); ok {
			if n <= 0 {
				return -1, -1
			}
			secs = n
		}
		hermesIn = time.Duration(secs) * time.Second
	} else { // unreadable 300, <= 0 gives up at once
		secs := 300
		if n, ok := hermesInt(yamlScalar(path, "approvals", "timeout")); ok {
			secs = max(n, 0)
		}
		hermesIn = time.Duration(secs) * time.Second
	}
	if hermesIn <= 2*expireEarly {
		return max(hermesIn/2, time.Second), hermesIn
	}
	return hermesIn - expireEarly, hermesIn
}

var yamlFloat = regexp.MustCompile(`^[-+]?[0-9]+\.[0-9]*$`)

// hermesInt reads a number as Python's int() does on what YAML gives: an integer, or a float cut toward zero.
func hermesInt(raw string) (int, bool) {
	if n, err := strconv.Atoi(raw); err == nil {
		return n, true
	}
	if yamlFloat.MatchString(raw) {
		if f, err := strconv.ParseFloat(raw, 64); err == nil {
			return int(f), true
		}
	}
	return 0, false
}

// expire closes an approval Hermes no longer waits on. Hermes sends no event when its wait runs out; the run just
// carries on as if denied, so without this the deck would keep live buttons that Hermes refuses.
func (b *Bridge) expire(task string, r *run, id string) {
	b.mu.Lock()
	ap, open := r.approvals[id]
	delete(r.approvals, id)
	if open {
		if r.expired == nil {
			r.expired = map[string]approval{}
		}
		r.expired[id] = ap
	}
	b.mu.Unlock()
	if !open {
		return
	}
	b.send(protocol.AgentMessage{Type: "approval.closed", Task: task, ID: id, Reason: protocol.ApprovalExpired})
	b.publishStatus()
}

// requestChoice sends a Hermes clarify question as choices (kind "choice"); with no choices it sends only the question, to be answered in text.
func (b *Bridge) requestChoice(ctx context.Context, task string, r *run, ev hermesEvent) {
	question := firstNonEmpty(ev.Question, ev.Desc, "어떻게 할까요?")
	if len(ev.Choices) == 0 {
		b.send(protocol.AgentMessage{Type: "message", Task: task, Text: question})
		return
	}
	ap := approval{requestID: ev.requestID(), clarify: true, generation: ev.Generation, choices: map[string]string{}}
	for _, c := range ev.Choices {
		ap.choices[c] = c
	}
	b.offerApproval(ctx, task, r, ap, protocol.AgentMessage{Type: "approval", Kind: "choice", Task: task, Question: question, Options: ev.Choices})
}
