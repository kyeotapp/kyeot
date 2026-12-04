package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/store"
)

// Approval differential test: random event orders run through the real hub, then an outside judge (the app's
// timeline rule) says for which ones its open approvals differ from the server's pending list.
// The judge is a command given by KYEOT_APPROVAL_DIFF_JUDGE (a node script in the app repo); without it only
// the fixed cases in testdata run, checked against the pending ids they record.

type diffStep struct {
	Op  string `json:"op"`            // ask, answer, end, cancel, say, close, idle, reply, drop, rejoin, unlink, restore
	ID  string `json:"id,omitempty"`  // approval id
	Arg string `json:"arg,omitempty"` // ask: question variant ("", "2", "choice"); answer: choice; end: result; close: reason
}

type diffCase struct {
	Steps   []diffStep       `json:"steps"`
	State   string           `json:"state"`
	Removed bool             `json:"removed"`
	Events  []protocol.Event `json:"events"`
	Pending []int64          `json:"pending"`          // event ids of the server's pending approvals for the task
	Broken  []string         `json:"broken,omitempty"` // server rules broken along the way (an approval back to life, waiting with nothing to answer)
	Legacy  bool             `json:"legacy,omitempty"` // without the server's own approval.closed, as in histories from before it wrote them
}

type diffFixture struct {
	Name    string     `json:"name"`
	Why     string     `json:"why"`
	Steps   []diffStep `json:"steps"`
	Pending []string   `json:"pending"` // approval ids the server must list
}

var diffOps = []struct {
	op     string
	weight int
}{{"ask", 6}, {"answer", 3}, {"end", 2}, {"cancel", 2}, {"say", 4}, {"close", 1}, {"idle", 1}, {"reply", 2}, {"drop", 1}, {"rejoin", 1}, {"unlink", 1}, {"restore", 1}}

func genSteps(r *rand.Rand) []diffStep {
	total := 0
	for _, o := range diffOps {
		total += o.weight
	}
	steps := make([]diffStep, 1+r.IntN(14))
	for i := range steps {
		n := r.IntN(total)
		op := ""
		for _, o := range diffOps {
			if n < o.weight {
				op = o.op
				break
			}
			n -= o.weight
		}
		s := diffStep{Op: op}
		id := []string{"a1", "a2"}[r.IntN(2)]
		switch op {
		case "ask":
			s.ID, s.Arg = id, []string{"", "", "2", "choice"}[r.IntN(4)]
		case "answer":
			s.ID, s.Arg = id, []string{"Yes", "Yes", "No", "Maybe"}[r.IntN(4)]
		case "end":
			s.Arg = []string{"done", "failed"}[r.IntN(2)]
		case "close":
			s.ID, s.Arg = id, []string{"expired", "withdrawn"}[r.IntN(2)]
		}
		steps[i] = s
	}
	return steps
}

// diffClient is a screen socket that never fills: it only keeps what the waits need.
type diffClient struct {
	mu     sync.Mutex
	drafts map[string]bool
	agents map[string]string
	wake   chan struct{}
}

func dialDiffClient(t *testing.T, url string) *diffClient {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(url, "http")+"/client?token="+decktest.OwnerToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	conn.SetReadLimit(-1)
	c := &diffClient{drafts: map[string]bool{}, agents: map[string]string{}, wake: make(chan struct{})}
	go func() {
		for {
			var m protocol.ClientMessage
			if wsjson.Read(ctx, conn, &m) != nil {
				return
			}
			c.mu.Lock()
			switch {
			case m.Type == "draft":
				c.drafts[m.Text] = true
			case m.Type == "agent" && m.Agent != nil:
				c.agents[m.Agent.ID] = m.Agent.State
			}
			close(c.wake)
			c.wake = make(chan struct{})
			c.mu.Unlock()
		}
	}()
	t.Cleanup(func() { conn.CloseNow(); cancel() })
	if err := conn.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	return c
}

func (c *diffClient) wait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	timeout := time.After(decktest.WaitLimit)
	for {
		c.mu.Lock()
		done, wake := ok(), c.wake
		c.mu.Unlock()
		if done {
			return
		}
		select {
		case <-wake:
		case <-timeout:
			t.Fatalf("timeout waiting for %s", what)
		}
	}
}

type diffRig struct {
	t     *testing.T
	h     *decktest.Harness
	c     *diffClient
	cases int
	marks int
	old   *store.Store // scratch store for legacy histories
}

func newDiffRig(t *testing.T) *diffRig {
	h := decktest.New(t)
	return &diffRig{t: t, h: h, c: dialDiffClient(t, h.URL)}
}

// diffAgent is one agent connection; it drains what the server sends so the server never drops it.
type diffAgent struct {
	conn   *websocket.Conn
	cancel func()
}

func (r *diffRig) connect(agentID, token string) *diffAgent {
	t := r.t
	t.Helper()
	r.c.mu.Lock()
	r.c.agents[agentID] = "" // wait for this connection's idle, not an earlier one
	r.c.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(r.h.URL, "http")+"/agent", &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}()
	r.c.wait(t, "agent idle", func() bool { return r.c.agents[agentID] == protocol.AgentIdle })
	return &diffAgent{conn: conn, cancel: cancel}
}

func (a *diffAgent) close() {
	a.conn.CloseNow()
	a.cancel()
}

// run plays the steps on a fresh agent and task and reads back what the server holds.
func (r *diffRig) run(steps []diffStep) diffCase {
	t, h := r.t, r.h
	t.Helper()
	r.cases++
	created := h.CreateAgent("diff-" + strconv.Itoa(r.cases))
	agentID := created.Agent.ID
	agent := r.connect(agentID, created.Token)
	var task protocol.Task
	if s := h.API("POST", "/api/tasks", map[string]string{"agentId": agentID, "text": "go"}, &task); s != http.StatusOK && s != http.StatusCreated {
		t.Fatalf("start task: %d", s)
	}
	removed := false
	var broken []string
	was, left, lastID := map[int64]bool{}, map[int64]bool{}, int64(0)
	snapshot := func(step int) {
		var pending []protocol.Event
		h.API("GET", "/api/approvals", nil, &pending)
		now := map[int64]bool{}
		for _, e := range pending {
			if e.TaskID != task.ID {
				continue
			}
			now[e.ID] = true
			switch {
			case left[e.ID]:
				broken = append(broken, fmt.Sprintf("step %d: approval event %d is pending again after it left the list", step, e.ID))
			case !was[e.ID] && e.ID <= lastID:
				broken = append(broken, fmt.Sprintf("step %d: approval event %d became pending though this step did not send it", step, e.ID))
			}
		}
		for id := range was {
			if !now[id] {
				left[id] = true
			}
		}
		was = now
		var events []protocol.Event
		h.API("GET", "/api/tasks/"+task.ID+"/events", nil, &events)
		for _, e := range events {
			lastID = max(lastID, e.ID)
		}
		var tasks []protocol.Task
		h.API("GET", "/api/tasks", nil, &tasks)
		for _, x := range tasks {
			if x.ID == task.ID && x.State == protocol.TaskWaiting && len(now) == 0 {
				broken = append(broken, fmt.Sprintf("step %d: task waiting with nothing pending", step))
			}
		}
	}
	snapshot(0)
	send := func(m protocol.AgentMessage) {
		m.Task = task.ID
		if err := wsjson.Write(context.Background(), agent.conn, m); err != nil {
			t.Fatal(err)
		}
		r.marks++
		mark := "mark-" + strconv.Itoa(r.marks)
		wsjson.Write(context.Background(), agent.conn, protocol.AgentMessage{Type: "draft", Task: task.ID, Text: mark})
		r.c.wait(t, mark, func() bool { return r.c.drafts[mark] })
		r.c.mu.Lock()
		delete(r.c.drafts, mark)
		r.c.mu.Unlock()
	}
	for step, s := range steps {
		switch s.Op {
		case "ask", "end", "close", "idle", "reply":
			if agent == nil {
				continue
			}
			switch s.Op {
			case "ask":
				m := protocol.AgentMessage{Type: "approval", ID: s.ID, Question: "Delete " + s.ID + s.Arg + "?", Options: []string{"Yes", "No"}}
				if s.Arg == "choice" {
					m.Kind = "choice"
				}
				send(m)
			case "end":
				send(protocol.AgentMessage{Type: "task.end", Result: s.Arg})
			case "close":
				send(protocol.AgentMessage{Type: "approval.closed", ID: s.ID, Reason: s.Arg})
			case "idle":
				send(protocol.AgentMessage{Type: "status", State: protocol.AgentIdle})
			case "reply":
				send(protocol.AgentMessage{Type: "message", Text: "ok"})
			}
		case "answer":
			h.API("POST", "/api/tasks/"+task.ID+"/approvals/"+s.ID, map[string]string{"choice": s.Arg}, nil)
		case "cancel":
			h.API("POST", "/api/tasks/"+task.ID+"/cancel", nil, nil)
		case "say":
			h.API("POST", "/api/tasks/"+task.ID+"/messages", map[string]string{"text": "more"}, nil)
		case "drop":
			if agent != nil {
				agent.close()
				agent = nil
				r.c.wait(t, "agent offline", func() bool { return r.c.agents[agentID] == protocol.AgentOffline })
			}
		case "rejoin":
			if agent == nil && !removed {
				agent = r.connect(agentID, created.Token)
			}
		case "unlink":
			if !removed {
				if st := h.API("DELETE", "/api/agents/"+agentID, nil, nil); st != http.StatusNoContent {
					t.Fatalf("unlink: %d", st)
				}
				removed = true
				if agent != nil {
					agent.close()
					agent = nil
				}
			}
		case "restore":
			if removed {
				var out struct{ Code string }
				if st := h.API("POST", "/api/agents/"+agentID+"/restore", nil, &out); st != http.StatusOK {
					t.Fatalf("restore: %d", st)
				}
				created.Token = r.pair(out.Code)
				removed = false
				agent = r.connect(agentID, created.Token) // a restored agent pairs and connects again
			}
		default:
			t.Fatalf("unknown op %q", s.Op)
		}
		snapshot(step + 1)
	}
	out := diffCase{Steps: steps, Removed: removed, Broken: broken}
	h.API("GET", "/api/tasks/"+task.ID+"/events", nil, &out.Events)
	var tasks []protocol.Task
	h.API("GET", "/api/tasks", nil, &tasks)
	for _, x := range tasks {
		if x.ID == task.ID {
			out.State = x.State
		}
	}
	var pending []protocol.Event
	h.API("GET", "/api/approvals", nil, &pending)
	out.Pending = []int64{}
	for _, e := range pending {
		if e.TaskID == task.ID {
			out.Pending = append(out.Pending, e.ID)
		}
	}
	if agent != nil {
		agent.close()
	}
	if !removed { // stay under the per-person agent cap
		h.API("DELETE", "/api/agents/"+agentID, nil, nil)
	}
	return out
}

func (r *diffRig) pair(code string) string {
	r.t.Helper()
	req, _ := http.NewRequest("POST", r.h.URL+"/pair/agent", strings.NewReader(`{"code":"`+code+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Kyeot-Pair", "1")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer res.Body.Close()
	var out struct{ Token string }
	if json.NewDecoder(res.Body).Decode(&out) != nil || out.Token == "" {
		r.t.Fatalf("pair: %d", res.StatusCode)
	}
	return out.Token
}

// legacy replays the case without the approval.closed events the server wrote itself (a history from before it
// wrote them, which old databases still hold) into a scratch store, and asks the store's own query what is pending.
func (r *diffRig) legacy(c diffCase) (diffCase, bool) {
	t := r.t
	t.Helper()
	if c.Removed || c.State == "" {
		return diffCase{}, false
	}
	if r.old == nil {
		st, err := store.Open(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		r.old = st
	}
	st, owner := r.old, r.old.OwnerID()
	a, _, err := st.CreateAgent(owner, "legacy")
	if err != nil {
		t.Fatal(err)
	}
	task, err := st.CreateTask(owner, a.ID, "legacy", store.NewTask{})
	if err != nil {
		t.Fatal(err)
	}
	out := diffCase{Steps: c.Steps, State: c.State, Legacy: true, Events: []protocol.Event{}, Pending: []int64{}}
	stripped := false
	for _, e := range c.Events {
		if e.Source == "server" && e.Type == "approval.closed" {
			stripped = true
			continue
		}
		ne, _, err := st.AddEventWithState(task.ID, e.Source, e.Type, e.Payload, "")
		if err != nil {
			t.Fatal(err)
		}
		out.Events = append(out.Events, ne)
	}
	if !stripped {
		return diffCase{}, false
	}
	if _, err := st.SetTaskState(task.ID, c.State); err != nil {
		t.Fatal(err)
	}
	pending, err := st.PendingApprovals(owner)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range pending {
		if e.TaskID == task.ID {
			out.Pending = append(out.Pending, e.ID)
		}
	}
	return out, true
}

// judge hands the cases (and their legacy forms) to the outside judge and returns, by case index, why they fail.
// A case also fails, without the judge, when it broke a server rule on the way (Broken). script "" checks only that.
func (r *diffRig) judge(script string, cases []diffCase) map[int]string {
	t := r.t
	t.Helper()
	out := map[int]string{}
	for i, c := range cases {
		if len(c.Broken) > 0 {
			out[i] = "server: " + strings.Join(c.Broken, "; ")
		}
	}
	if script == "" || len(cases) == 0 {
		return out
	}
	all, owner := slices.Clone(cases), make([]int, len(cases))
	for i := range owner {
		owner[i] = i
	}
	for i, c := range cases {
		if l, ok := r.legacy(c); ok {
			all, owner = append(all, l), append(owner, i)
		}
	}
	f := filepath.Join(t.TempDir(), "cases.json")
	data, _ := json.Marshal(all)
	if err := os.WriteFile(f, data, 0o600); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd := exec.Command("node", script, f)
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("judge: %v: %s", err, stderr.String())
	}
	var res struct {
		Diff map[string]string `json:"diff"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("judge output %q: %v", raw, err)
	}
	for k, why := range res.Diff {
		j, _ := strconv.Atoi(k)
		if all[j].Legacy {
			why = "legacy history: " + why
		}
		if _, dup := out[owner[j]]; !dup {
			out[owner[j]] = "app and server differ, " + why
		}
	}
	return out
}

// minimize drops steps one at a time while the case still fails.
func (r *diffRig) minimize(script string, steps []diffStep) ([]diffStep, string) {
	reason := r.judge(script, []diffCase{r.run(steps)})[0]
	for {
		var cands []diffCase
		for i := range steps {
			cands = append(cands, r.run(slices.Delete(slices.Clone(steps), i, i+1)))
		}
		fails := r.judge(script, cands)
		next := -1
		for i := range cands {
			if _, ok := fails[i]; ok {
				next = i
				break
			}
		}
		if next < 0 {
			return steps, reason
		}
		steps, reason = cands[next].Steps, fails[next]
	}
}

func envInt(name string, def uint64) uint64 {
	if v, err := strconv.ParseUint(os.Getenv(name), 10, 64); err == nil {
		return v
	}
	return def
}

func loadDiffFixtures(t *testing.T) []diffFixture {
	t.Helper()
	data, err := os.ReadFile("testdata/approval_diff_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx []diffFixture
	if err := json.Unmarshal(data, &fx); err != nil {
		t.Fatal(err)
	}
	return fx
}

func pendingIDs(c diffCase) []string {
	ids := []string{}
	for _, e := range c.Events {
		if slices.Contains(c.Pending, e.ID) {
			var p struct{ ID string }
			json.Unmarshal(e.Payload, &p)
			ids = append(ids, p.ID)
		}
	}
	return ids
}

// The fixed cases: minimal orders that once failed, with the pending list the server must give.
func TestApprovalDiffFixtures(t *testing.T) {
	r := newDiffRig(t)
	fx := loadDiffFixtures(t)
	var cases []diffCase
	for _, f := range fx {
		c := r.run(f.Steps)
		if got := pendingIDs(c); !slices.Equal(got, f.Pending) {
			t.Errorf("%s: pending %v, want %v", f.Name, got, f.Pending)
		}
		cases = append(cases, c)
	}
	for i, why := range r.judge(os.Getenv("KYEOT_APPROVAL_DIFF_JUDGE"), cases) {
		t.Errorf("%s: %s", fx[i].Name, why)
	}
}

// Without a judge it only checks that no approval comes back to life, on fewer cases.
// KYEOT_APPROVAL_DIFF_JUDGE=<app>/e2e/approval-diff-judge.mjs go test ./internal/server -run TestApprovalDifferential
// KYEOT_APPROVAL_DIFF_SEED, KYEOT_APPROVAL_DIFF_N change the run; KYEOT_APPROVAL_DIFF_OUT keeps the cases file.
const diffWorkers = 4

func TestApprovalDifferential(t *testing.T) {
	script := os.Getenv("KYEOT_APPROVAL_DIFF_JUDGE")
	defN := uint64(4000)
	if script == "" {
		defN = 200
	}
	if testing.Short() {
		defN = 50
	}
	seed, n := envInt("KYEOT_APPROVAL_DIFF_SEED", 1), int(envInt("KYEOT_APPROVAL_DIFF_N", defN))
	rnd := rand.New(rand.NewPCG(seed, 319))
	steps := make([][]diffStep, n)
	for i := range steps {
		steps[i] = genSteps(rnd)
	}
	cases := make([]diffCase, n)
	var wg sync.WaitGroup
	for w := range diffWorkers {
		rig := newDiffRig(t) // one server each; the cases are fixed by the seed, so the split does not change them
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := w; i < n; i += diffWorkers {
				cases[i] = rig.run(steps[i])
			}
		}()
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	r := newDiffRig(t)
	if out := os.Getenv("KYEOT_APPROVAL_DIFF_OUT"); out != "" {
		data, _ := json.MarshalIndent(cases, "", " ")
		if err := os.WriteFile(out, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fails := r.judge(script, cases)
	t.Logf("seed %d: %d cases, %d fail (judge %v)", seed, n, len(fails), script != "")
	seen := map[string]bool{}
	reported := 0
	for i := range cases {
		if _, ok := fails[i]; !ok || reported >= 5 {
			continue
		}
		steps, why := r.minimize(script, cases[i].Steps)
		data, _ := json.Marshal(steps)
		if seen[string(data)] {
			continue
		}
		seen[string(data)] = true
		reported++
		t.Errorf("case %d of seed %d: %s\nminimal steps: %s", i, seed, why, data)
	}
}
