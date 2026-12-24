package hermesbridge

import (
	"cmp"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/kyeotapp/kyeot/internal/protocol"
)

const runWindow = 14 * 24 * time.Hour

// routineRuns turns the last two weeks of cron/output/<routine>/<time>.md into routine.run messages, oldest first.
// "<routine>/<time>" entries marked in seen are skipped. The body is cut at 64KB.
func routineRuns(home string, now time.Time, seen func(key string) bool) []protocol.AgentMessage {
	names := map[string]string{}
	for _, j := range readJobs(home) {
		names[j.ID] = cmp.Or(j.Name, j.ID)
	}
	root := filepath.Join(home, "cron", "output")
	dirs, _ := os.ReadDir(root)
	var out []protocol.AgentMessage
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		files, _ := os.ReadDir(filepath.Join(root, d.Name()))
		for _, f := range files {
			run, ok := strings.CutSuffix(f.Name(), ".md")
			if !ok {
				continue
			}
			at, err := time.ParseInLocation("2006-01-02_15-04-05", run, time.Local)
			if err != nil || now.Sub(at) > runWindow || (seen != nil && seen(d.Name()+"/"+run)) {
				continue
			}
			raw, err := readHead(filepath.Join(root, d.Name(), f.Name()), 4*maxRoutineText)
			if err != nil {
				continue
			}
			text := runBody(string(raw))
			msg := protocol.AgentMessage{Type: "routine.run", Routine: d.Name(),
				RoutineName: cmp.Or(names[d.Name()], d.Name()), Run: run, At: at.UnixMilli()}
			switch {
			case runFailed(string(raw), names[d.Name()]):
				msg.OK, text = new(bool), cmp.Or(text, noFailureReason)
			case text == "" || quietRun(text): // kept only in the run history, not as a conversation
				msg.Quiet, text = true, ""
			}
			msg.Text = clipText(text, maxRoutineText)
			out = append(out, msg)
		}
	}
	slices.SortFunc(out, func(a, b protocol.AgentMessage) int { return cmp.Compare(a.At, b.At) })
	return out
}

const noFailureReason = "실패했어요"

// failedStatus is a failed or blocked Status line with only header lines before it, so text the job printed never counts.
var failedStatus = regexp.MustCompile(`^(?:\r?\n|\*\*(?:Job ID|Run Time|Schedule|Mode):\*\*[^\n]*\n)*\*\*Status:\*\* [^\n]*(?i:failed|blocked)`)

// runFailed recognizes every run document Hermes 0.22.4 writes for a failed run (cron/scheduler.py, scheduler_authority.py):
// "(FAILED)" after the job's name, a failed or blocked Status, a bare "Error:" body, or an agent answer opening with its failure marker.
func runFailed(md, name string) bool {
	if !strings.HasPrefix(md, "# Cron Job:") {
		return false
	}
	md = strings.ReplaceAll(md, "\r\n", "\n")
	end := strings.Index(md, "\n\n**Job ID:** ") // an unnamed job's title is the start of its prompt, line breaks included
	if end < 0 {                                 // the shortest failure documents have no Job ID line
		known := "# Cron Job: " + name
		if !strings.HasPrefix(md, known) {
			known = ""
		}
		if end = strings.Index(md[len(known):], "\n\n"); end >= 0 {
			end += len(known)
		}
	}
	if end < 0 {
		return false
	}
	title, rest := strings.TrimSpace(strings.TrimPrefix(md[:end], "# Cron Job:")), md[end+2:]
	if (strings.HasSuffix(title, " (FAILED)") && title != name) || strings.HasPrefix(rest, "Error: ") || failedStatus.MatchString(rest) {
		return true
	}
	answer, _ := agentAnswer(md)
	first, _, _ := strings.Cut(answer, "\n")
	return strings.TrimSpace(first) == "[CRON_FAILURE]"
}

// quietRun checks whether Hermes would deliver nothing for this body: a silence marker (hermesSilent),
// "(No response generated)", or only local-address success replies ({"ok":true,...}, no reason).
// false if there is even one line of failure reply or human-visible text.
func quietRun(body string) bool {
	if hermesSilent(body) || strings.TrimSpace(body) == noResponse {
		return true
	}
	for line := range strings.Lines(body) {
		line = strings.TrimSpace(line)
		if line == "" || silenceMarker(line) {
			continue
		}
		var ack struct {
			OK     *bool  `json:"ok"`
			Reason string `json:"reason"`
		}
		if json.Unmarshal([]byte(line), &ack) != nil || ack.OK == nil || !*ack.OK || ack.Reason != "" {
			return false
		}
	}
	return true
}

// Hermes 0.22.4 gateway/response_filters.py is_autonomous_silence_response.
var silenceMarkers = map[string]bool{"[SILENT]": true, "SILENT": true, "NO_REPLY": true, "NO REPLY": true,
	"[静默]": true, "静默": true, "[沉默]": true, "沉默": true}

const noResponse = "(No response generated)" // what Hermes logs for an empty answer

// hermesSilent: a marker as the whole response or its first or last line, or a bracketed marker opening it.
func hermesSilent(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	up := strings.ToUpper(s)
	for m := range silenceMarkers {
		if strings.HasPrefix(m, "[") && strings.HasPrefix(up, m) {
			return true
		}
	}
	var lines []string
	for l := range strings.Lines(s) {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	return silenceMarker(s) || silenceMarker(lines[0]) || silenceMarker(lines[len(lines)-1])
}

func silenceMarker(s string) bool {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n == 0 || n > 64 {
		return false
	}
	edge := func(r rune) bool { return r != '[' && r != ']' && unicode.IsPunct(r) }
	for _, f := range []string{s, strings.TrimSpace(strings.TrimFunc(s, edge))} {
		if silenceMarkers[strings.Join(strings.Fields(strings.ToUpper(f)), " ")] {
			return true
		}
	}
	return false
}

// readHead reads only the first n bytes.
func readHead(path string, n int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, n))
}

var (
	headerRule    = regexp.MustCompile(`(?m)^---[ \t]*\r?$`)
	quietStatus   = regexp.MustCompile(`(?m)^\*\*Status:\*\* (silent|no_change)\b`) // Hermes delivers neither (cron/scheduler.py SILENT_MARKER)
	headerMeta    = regexp.MustCompile(`^(# Cron Job:.*|\*\*(Job ID|Run Time|Schedule|Mode|Prompt Characters):\*\*.*)$`)
	statusLabel   = regexp.MustCompile(`^\*\*Status:\*\*\s*(.*)`)
	promptFrame   = regexp.MustCompile(`(?m)^\*\*Prompt Characters:\*\* (\d+)\n## Prompt\n\n`)
	responseFrame = regexp.MustCompile(`^\*\*Response Characters:\*\* (\d+)\n## Response\n\n`)
)

const wakeGateSkipped = "Script gate returned `wakeAgent=false`" // a silent run with no Status line (cron/scheduler.py)

// runBody is what a "# Cron Job: …" run document says: the agent's answer after "## Response",
// the text after the first --- line, or the header-less rest of a status report. "" when Hermes kept the run silent.
func runBody(md string) string {
	if !strings.HasPrefix(md, "# Cron Job") {
		return strings.TrimSpace(md)
	}
	if answer, ok := agentAnswer(md); ok {
		return answer
	}
	if loc := headerRule.FindStringIndex(md); loc != nil {
		if quietStatus.MatchString(md[:loc[0]]) {
			return ""
		}
		return strings.TrimSpace(md[loc[1]:])
	}
	if quietStatus.MatchString(md) || strings.Contains(md, wakeGateSkipped) {
		return ""
	}
	var keep []string
	for line := range strings.Lines(md) {
		if !headerMeta.MatchString(strings.TrimRight(line, "\r\n")) {
			keep = append(keep, statusLabel.ReplaceAllString(line, "$1"))
		}
	}
	return strings.TrimSpace(strings.Join(keep, ""))
}

// agentAnswer follows Hermes 0.22.4 cron/scheduler_prompt.py _archive_answer for an agent run (a "## Prompt"
// before any --- line): skip the prompt by its character count when framed, else take what follows the last
// "## Response". A failed run (scheduler_diagnostics.py format_run_error) leads with the traceback's last line.
// A prompt with no usable answer gives "", true. Counts are in runes.
func agentAnswer(md string) (string, bool) {
	prompt := strings.Index(md, "\n## Prompt\n\n")
	if loc := headerRule.FindStringIndex(md); prompt < 0 || (loc != nil && loc[0] < prompt) {
		return "", false
	}
	m := promptFrame.FindStringSubmatchIndex(md)
	framed := m != nil && m[1]-len("## Prompt\n\n") == prompt+1
	if framed {
		n, _ := strconv.Atoi(md[m[2]:m[3]])
		if at := runeOffset(md[m[1]:], n); at >= 0 && strings.HasPrefix(md[m[1]+at:], "\n\n") {
			rest := md[m[1]+at+2:]
			if f := responseFrame.FindStringSubmatchIndex(rest); f != nil {
				k, _ := strconv.Atoi(rest[f[2]:f[3]])
				if end := runeOffset(rest[f[1]:], k); end >= 0 {
					return strings.TrimSpace(rest[f[1]:][:end]), true
				}
			}
		}
	}
	resp, fail := strings.LastIndex(md, "## Response"), strings.LastIndex(md, errorBlock)
	if fail > resp {
		trace := strings.TrimSpace(md[fail+len("\n## Error\n"):])
		var last string
		for line := range strings.Lines(strings.Trim(trace, "`\n ")) {
			if line = strings.TrimSpace(line); line != "" {
				last = line
			}
		}
		if last == "" {
			return strings.TrimSpace(strings.TrimPrefix(strings.SplitN(md, "\n", 2)[0], "# Cron Job:")), true
		}
		return last + "\n\n" + trace, true
	}
	if resp >= 0 && !framed {
		return strings.TrimSpace(md[resp+len("## Response"):]), true
	}
	return "", true
}

const errorBlock = "\n## Error\n\n```"

// runeOffset is the byte index after n runes of s, or -1 if s is shorter.
func runeOffset(s string, n int) int {
	for i := range s {
		if n == 0 {
			return i
		}
		n--
	}
	if n == 0 {
		return len(s)
	}
	return -1
}
