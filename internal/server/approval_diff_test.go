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
	"sort"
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
// timeline rule) says where its open approvals differ from the server's pending list, after every step.
// The judge is a command given by KYEOT_APPROVAL_DIFF_JUDGE (a node script in the app repo); without it only
// the server rules (Broken) and the fixed cases in testdata are checked.

type diffStep struct {
	Op  string `json:"op"`            // ask, answer, end, cancel, say, edit, close, idle, reply, drop, rejoin, unlink, restore, start2
	T   int    `json:"t,omitempty"`   // which task of the agent: 0 the first, 1 the one start2 opens
	ID  string `json:"id,omitempty"`  // approval id
	Arg string `json:"arg,omitempty"` // ask: question variant ("", "2", "choice"); answer: choice; end: result; close: reason
}

// diffView is one task as the server holds it after a step: its first N events, its state and pending approvals.
type diffView struct {
	Task    int     `json:"task"`
	Step    int     `json:"step"`
	N       int     `json:"n"`
	State   string  `json:"state"`
	Pending []int64 `json:"pending"`
}

type diffCase struct {
	Steps  []diffStep         `json:"steps"`
	Events [][]protocol.Event `json:"events"` // per task, at the end; events only grow, so a view's are the first N
	Views  []diffView         `json:"views"`  // views of an unlinked agent are left out: the app drops its tasks
	Broken []string           `json:"broken,omitempty"`
	Legacy bool               `json:"legacy,omitempty"` // without the server's own approval.closed, as in histories from before it wrote them
}

type diffFixture struct {
	Name    string     `json:"name"`
	Why     string     `json:"why"`
	Steps   []diffStep `json:"steps"`
	Pending []string   `json:"pending"` // approval ids the server must list for the first task at the end
}

var diffOps = []struct {
	op     string
	weight int
}{{"ask", 6}, {"answer", 3}, {"end", 2}, {"cancel", 2}, {"say", 4}, {"edit", 2}, {"close", 1}, {"idle", 1}, {"reply", 2}, {"drop", 1}, {"rejoin", 1}, {"unlink", 1}, {"restore", 1}, {"start2", 1}}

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
		if op != "start2" && r.IntN(4) == 0 {
			s.T = 1
		}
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

// run plays the steps on a fresh agent and reads back, after every step, what the server holds for its tasks.
func (r *diffRig) run(steps []diffStep) diffCase {
	t, h := r.t, r.h
	t.Helper()
	r.cases++
	created := h.CreateAgent("diff-" + strconv.Itoa(r.cases))
	agentID := created.Agent.ID
	agent := r.connect(agentID, created.Token)
	var tasks []string
	start := func() {
		var task protocol.Task
		if s := h.API("POST", "/api/tasks", map[string]string{"agentId": agentID, "text": "go"}, &task); s != http.StatusOK && s != http.StatusCreated {
			t.Fatalf("start task: %d", s)
		}
		tasks = append(tasks, task.ID)
	}
	start()
	removed := false
	out := diffCase{Steps: steps}
	was, left, lastID := map[int64]bool{}, map[int64]bool{}, int64(0)
	events, lastUser := map[string][]protocol.Event{}, map[string]int64{}
	snapshot := func(step int) {
		var pending []protocol.Event
		h.API("GET", "/api/approvals", nil, &pending)
		var list []protocol.Task
		h.API("GET", "/api/tasks", nil, &list)
		state := map[string]string{}
		for _, x := range list {
			state[x.ID] = x.State
		}
		now := map[int64]bool{}
		for _, e := range pending {
			if !slices.Contains(tasks, e.TaskID) {
				continue
			}
			now[e.ID] = true
			switch { // an approval that left the list, or was not pending when it arrived, never becomes pending
			case left[e.ID]:
				out.Broken = append(out.Broken, fmt.Sprintf("step %d: approval event %d is pending again after it left the list", step, e.ID))
			case !was[e.ID] && e.ID <= lastID:
				out.Broken = append(out.Broken, fmt.Sprintf("step %d: approval event %d became pending though this step did not send it", step, e.ID))
			}
		}
		for id := range was {
			if !now[id] {
				left[id] = true
			}
		}
		was = now
		for ti, id := range tasks {
			var evs []protocol.Event
			if h.API("GET", "/api/tasks/"+id+"/events", nil, &evs) == http.StatusOK {
				events[id] = evs
			}
			for _, e := range events[id] {
				lastID = max(lastID, e.ID)
				if e.Type == "user_message" || e.Type == "task.start" {
					lastUser[id] = e.ID
				}
			}
			mine := []int64{}
			for _, e := range pending {
				if e.TaskID == id {
					mine = append(mine, e.ID)
				}
			}
			switch {
			case removed && len(mine) > 0:
				out.Broken = append(out.Broken, fmt.Sprintf("step %d: task %d of an unlinked agent lists approvals", step, ti))
			case removed:
			case state[id] == protocol.TaskWaiting && len(mine) == 0:
				out.Broken = append(out.Broken, fmt.Sprintf("step %d: task %d waiting with nothing pending", step, ti))
				fallthrough
			default:
				out.Views = append(out.Views, diffView{Task: ti, Step: step, N: len(events[id]), State: state[id], Pending: mine})
			}
		}
	}
	snapshot(0)
	send := func(m protocol.AgentMessage) {
		if err := wsjson.Write(context.Background(), agent.conn, m); err != nil {
			t.Fatal(err)
		}
		r.marks++
		mark := "mark-" + strconv.Itoa(r.marks)
		wsjson.Write(context.Background(), agent.conn, protocol.AgentMessage{Type: "draft", Task: tasks[0], Text: mark})
		r.c.wait(t, mark, func() bool { return r.c.drafts[mark] })
		r.c.mu.Lock()
		delete(r.c.drafts, mark)
		r.c.mu.Unlock()
	}
	for step, s := range steps {
		task := ""
		if s.T < len(tasks) {
			task = tasks[s.T]
		}
		switch s.Op {
		case "ask", "end", "close", "idle", "reply":
			if agent == nil || task == "" {
				break
			}
			switch s.Op {
			case "ask":
				m := protocol.AgentMessage{Type: "approval", Task: task, ID: s.ID, Question: "Delete " + s.ID + s.Arg + "?", Options: []string{"Yes", "No"}}
				if s.Arg == "choice" {
					m.Kind = "choice"
				}
				send(m)
			case "end":
				send(protocol.AgentMessage{Type: "task.end", Task: task, Result: s.Arg})
			case "close":
				send(protocol.AgentMessage{Type: "approval.closed", Task: task, ID: s.ID, Reason: s.Arg})
			case "idle":
				send(protocol.AgentMessage{Type: "status", State: protocol.AgentIdle})
			case "reply":
				send(protocol.AgentMessage{Type: "message", Task: task, Text: "ok"})
			}
		case "answer", "cancel", "say", "edit":
			if task == "" {
				break
			}
			switch s.Op {
			case "answer":
				h.API("POST", "/api/tasks/"+task+"/approvals/"+s.ID, map[string]string{"choice": s.Arg}, nil)
			case "cancel":
				h.API("POST", "/api/tasks/"+task+"/cancel", nil, nil)
			case "say":
				h.API("POST", "/api/tasks/"+task+"/messages", map[string]string{"text": "more"}, nil)
			case "edit": // the app offers to edit the last message of mine, whatever the task's state
				if id := lastUser[task]; id != 0 {
					h.API("POST", "/api/tasks/"+task+"/messages", map[string]string{"text": "fixed", "editId": strconv.FormatInt(id, 10)}, nil)
				}
			}
		case "start2":
			if len(tasks) == 1 && agent != nil {
				start()
			}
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
				var res struct{ Code string }
				if st := h.API("POST", "/api/agents/"+agentID+"/restore", nil, &res); st != http.StatusOK {
					t.Fatalf("restore: %d", st)
				}
				created.Token = r.pair(res.Code)
				removed = false
				agent = r.connect(agentID, created.Token) // a restored agent pairs and connects again
			}
		default:
			t.Fatalf("unknown op %q", s.Op)
		}
		snapshot(step + 1)
	}
	for _, id := range tasks {
		out.Events = append(out.Events, events[id])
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

// legacy replays each task's final events without the approval.closed the server wrote itself (a history from
// before it wrote them, which old databases still hold) into a scratch store, and asks the store's own query.
func (r *diffRig) legacy(c diffCase) (diffCase, bool) {
	t := r.t
	t.Helper()
	if r.old == nil {
		st, err := store.Open(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		r.old = st
	}
	st, owner := r.old, r.old.OwnerID()
	out := diffCase{Steps: c.Steps, Legacy: true}
	stripped := false
	for ti, evs := range c.Events {
		final := -1
		for i, v := range c.Views {
			if v.Task == ti && v.N == len(evs) {
				final = i
			}
		}
		a, _, err := st.CreateAgent(owner, "legacy")
		if err != nil {
			t.Fatal(err)
		}
		task, err := st.CreateTask(owner, a.ID, "legacy", store.NewTask{})
		if err != nil {
			t.Fatal(err)
		}
		kept := []protocol.Event{}
		for _, e := range evs {
			if e.Source == "server" && e.Type == "approval.closed" {
				stripped = true
				continue
			}
			ne, _, err := st.AddEventWithState(task.ID, e.Source, e.Type, e.Payload, "")
			if err != nil {
				t.Fatal(err)
			}
			kept = append(kept, ne)
		}
		out.Events = append(out.Events, kept)
		if final < 0 { // unlinked at the end: the app shows nothing to compare
			continue
		}
		v := c.Views[final]
		if _, err := st.SetTaskState(task.ID, v.State); err != nil {
			t.Fatal(err)
		}
		pending, err := st.PendingApprovals(owner)
		if err != nil {
			t.Fatal(err)
		}
		lv := diffView{Task: ti, Step: v.Step, N: len(kept), State: v.State, Pending: []int64{}}
		for _, e := range pending {
			if e.TaskID == task.ID {
				lv.Pending = append(lv.Pending, e.ID)
			}
		}
		out.Views = append(out.Views, lv)
	}
	return out, stripped && len(out.Views) > 0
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
	keys := make([]int, 0, len(res.Diff))
	for k := range res.Diff {
		j, _ := strconv.Atoi(k)
		keys = append(keys, j)
	}
	sort.Ints(keys) // a case and its legacy form: the live one reports first
	for _, j := range keys {
		why := res.Diff[strconv.Itoa(j)]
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

// pendingIDs are the approval ids the server lists for the first task at the end (none if the agent is unlinked).
func pendingIDs(c diffCase) []string {
	ids := []string{}
	last := len(c.Steps)
	for _, v := range c.Views {
		if v.Task != 0 || v.Step != last {
			continue
		}
		for _, e := range c.Events[0] {
			if slices.Contains(v.Pending, e.ID) {
				var p struct{ ID string }
				json.Unmarshal(e.Payload, &p)
				ids = append(ids, p.ID)
			}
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
	fails := r.judge(os.Getenv("KYEOT_APPROVAL_DIFF_JUDGE"), cases)
	for i, f := range fx {
		if why, ok := fails[i]; ok {
			t.Errorf("%s: %s", f.Name, why)
		}
	}
}

const diffWorkers = 4

// Without a judge it only checks the server rules, on fewer cases. Under -race each case is about ten times slower.
// KYEOT_APPROVAL_DIFF_JUDGE=<app>/e2e/approval-diff-judge.mjs go test ./internal/server -run TestApprovalDifferential
// KYEOT_APPROVAL_DIFF_SEED, KYEOT_APPROVAL_DIFF_N change the run; KYEOT_APPROVAL_DIFF_OUT keeps the cases file.
func TestApprovalDifferential(t *testing.T) {
	script := os.Getenv("KYEOT_APPROVAL_DIFF_JUDGE")
	defN := uint64(4000)
	switch {
	case testing.Short():
		defN = 50
	case script == "" || raceEnabled:
		defN = 200
	}
	seed, n := envInt("KYEOT_APPROVAL_DIFF_SEED", 1), int(envInt("KYEOT_APPROVAL_DIFF_N", defN))
	rnd := rand.New(rand.NewPCG(seed, 319))
	steps := make([][]diffStep, n)
	for i := range steps {
		steps[i] = genSteps(rnd)
	}
	cases := make([]diffCase, n)
	t.Run("run", func(t *testing.T) { // returns once the parallel workers below are done
		for w := range diffWorkers {
			t.Run(strconv.Itoa(w), func(t *testing.T) {
				t.Parallel()
				rig := newDiffRig(t) // one server each; the cases are fixed by the seed, so the split does not change them
				for i := w; i < n; i += diffWorkers {
					cases[i] = rig.run(steps[i])
				}
			})
		}
	})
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
