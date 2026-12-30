package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/push"
	"github.com/kyeotapp/kyeot/internal/report"
	"github.com/kyeotapp/kyeot/internal/store"
	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

// ActionError is the reason a user request was rejected, with an HTTP status code.
type ActionError struct {
	Status int
	Msg    string
	Guide  string // the guide page that explains it, for ui.ack; may be empty
}

func (e *ActionError) Error() string { return e.Msg }

func reject(status int, msg string) error { return &ActionError{Status: status, Msg: msg} }

// hub holds connected agents and screens and relays messages.
// Storing and delivering share one lock (mu) so every screen sees events in the same order.
type hub struct {
	mu        sync.Mutex
	store     *store.Store
	agents    map[string]*peer
	clients   map[*peer]string
	gone      map[string]*time.Timer // disconnected agents. Tasks are closed if they do not return within grace
	leftover  *time.Timer            // closing of tasks left by the previous process
	leftDue   bool                   // grace period for leftover tasks has passed
	left      map[string]int64       // leftover task -> last event id at startup. Removed if news arrives after that
	grace     time.Duration
	unsettled map[string]time.Time // finished task -> until when its agent may still be at work in it (unsettled.go)
	closing   bool                 // server is shutting down. Disconnects are not stored (so state a new process already wrote is not overwritten)
	forgets   map[string]bool      // agents that restart with the server and lose memory (same-computer Hermes adapter)
	live      map[string]string    // last state written for attached agents. Restored if the stored state is overwritten from outside

	push      push.Sender                         // nil turns push off
	sign      func(protocol.Event) protocol.Event // re-signs attachment addresses. nil leaves them as is
	signFile  func(id string) string              // signs one attachment's address. nil means no address
	dropFiles func(why string, ids []string)      // deletes attachment files. nil keeps them
	pushCtx   context.Context
	pushes    sync.WaitGroup

	ackHint string // guide page for the notes of the ui.* or data.* message being handled (hint)

	sensorData    map[string]store.DataRow // bundles the server measured on this computer. Not stored (re-measured at startup)
	sensorRefresh map[string]func()        // nil if sensors are off
	sensorRebuild map[string]func() json.RawMessage
	sensorStale   time.Duration
	sensorSeq     map[string]int // upload count per bundle. Basis for a refresh request waiting on a new bundle
	sensorPub     chan struct{}  // closed and recreated each time a server sensor bundle arrives
	sensorWait    time.Duration
	fences        map[string][]draftFence // agent → writes refused for a while after the person stopped a tab edit (drafts.go)
	sensorStop    <-chan struct{}         // closed when the server closes. Ends refresh waits

	modelChecks map[string]*modelCheck

	featureWarned map[string]bool // agents whose unknown hello feature names were already logged as dropped
}

func newHub(s *store.Store) *hub {
	return &hub{store: s, agents: map[string]*peer{}, clients: map[*peer]string{}, gone: map[string]*time.Timer{}, grace: time.Minute, live: map[string]string{}, unsettled: map[string]time.Time{}, sensorData: map[string]store.DataRow{}, sensorSeq: map[string]int{}, sensorPub: make(chan struct{}), sensorWait: 15 * time.Second, fences: map[string][]draftFence{}}
}

func (h *hub) toClients(ownerID string, msg protocol.ClientMessage) {
	var data []byte
	for p, owner := range h.clients {
		if owner != ownerID {
			continue
		}
		if data == nil {
			data, _ = json.Marshal(msg) // once, even with many screens
		}
		p.sendRaw(data)
	}
}

// audience logs TaskAudience errors and passes them on.
func (h *hub) audience(ownerID, taskID string) []string {
	ids, err := h.store.TaskAudience(ownerID, taskID)
	if err != nil {
		log.Printf("task %s audience: %v", taskID, err)
	}
	return ids
}

// roomMembers logs RoomMembers errors and passes them on.
func (h *hub) roomMembers(roomID string) []store.Member {
	members, err := h.store.RoomMembers(roomID)
	if err != nil {
		log.Printf("room %s members: %v", roomID, err)
	}
	return members
}

// toTask sends to the task owner and to members of shared rooms that hold the task as a post. Hidden tasks go to no one.
func (h *hub) toTask(ownerID, taskID string, msg protocol.ClientMessage) {
	if h.store.TaskHidden(taskID) {
		if (msg.Type == "event" || msg.Type == "draft") && h.store.ScreenOfTask(taskID) != "" {
			h.toClients(ownerID, msg) // a screen chat: its sheet follows it, lists never see it
		}
		return
	}
	h.toClients(ownerID, msg)
	if !h.othersOnline(ownerID) {
		return // alone, so no need to look up members
	}
	if msg.Event != nil && msg.Event.Type == protocol.EventScreen {
		return // a member cannot open the owner's screens
	}
	for _, m := range h.audience(ownerID, taskID) {
		if m != ownerID {
			h.toClients(m, msg)
		}
	}
}

func (h *hub) othersOnline(ownerID string) bool {
	for _, o := range h.clients {
		if o != ownerID {
			return true
		}
	}
	return false
}

// toRoom sends to the room owner and members. Shared is turned on for members.
func (h *hub) toRoom(ownerID string, r protocol.Room) {
	h.toClients(ownerID, protocol.ClientMessage{Type: "room", Room: &r})
	h.toRoomMembers(ownerID, r)
}

// toRoomMembers sends the members' copy of the owner's room. The owner's own list settings (pin, group) stay out.
func (h *hub) toRoomMembers(ownerID string, r protocol.Room) {
	members := h.roomMembers(r.ID)
	if len(members) == 0 {
		return
	}
	ownerName := h.store.OwnerName(ownerID)
	for _, m := range members {
		shared := r
		shared.Shared, shared.OwnerName, shared.CanAsk = true, ownerName, m.Role == store.RoleAgent
		shared.Pinned, shared.GroupID = nil, ""
		h.markAgentOffline(&shared)
		h.toClients(m.OwnerID, protocol.ClientMessage{Type: "room", Room: &shared})
	}
}

// markAgentOffline marks the copy of a member who may ask (CanAsk) when the owner's agent is detached: the same check as requireOnline,
// so the app closes the ask box before the server would refuse it. Read-only members are not told. Set CanAsk first. Hold the hub lock.
func (h *hub) markAgentOffline(r *protocol.Room) {
	if r.Shared && r.CanAsk {
		r.AgentOffline = h.agents[r.AgentID] == nil
	}
}

// MarkAgentOffline is markAgentOffline for callers outside the hub lock.
func (h *hub) MarkAgentOffline(rooms []protocol.Room) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range rooms {
		h.markAgentOffline(&rooms[i])
	}
}

// agentRoomsToMembers resends the agent's rooms to their members when it attaches or detaches, so their ask box follows at once. Hold the hub lock.
func (h *hub) agentRoomsToMembers(ownerID, agentID string) {
	if !h.othersOnline(ownerID) {
		return // members who come later read it from GET /api/rooms
	}
	rooms, err := h.store.SharedRoomsOfAgent(ownerID, agentID)
	if err != nil {
		log.Printf("agent %s rooms: %v", agentID, err)
		return
	}
	for _, r := range rooms {
		h.toRoomMembers(ownerID, r)
	}
}

func (h *hub) toAgent(agentID string, msg protocol.ServerMessage) {
	if p := h.agents[agentID]; p != nil {
		p.send(msg)
	}
}

func (h *hub) publishAgent(ownerID, agentID, state string) error {
	a, err := h.store.SetAgentState(agentID, state)
	if err != nil {
		return err
	}
	if state == protocol.AgentOffline {
		delete(h.live, agentID)
	} else {
		h.live[agentID] = state
	}
	h.toClients(ownerID, protocol.ClientMessage{Type: "agent", Agent: &a})
	return nil
}

// locked stores and delivers under the single hub lock. Inside f, only toRoom and toClients, which do not lock, may be used
func (h *hub) locked(f func() error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return f()
}

// saveRoom stores the room and, on success, delivers it under the same lock
func (h *hub) saveRoom(ownerID string, save func() (protocol.Room, error)) (protocol.Room, error) {
	var r protocol.Room
	err := h.locked(func() error {
		var err error
		if r, err = save(); err == nil {
			h.toRoom(ownerID, r)
		}
		return err
	})
	return r, err
}

func (h *hub) publishTask(ownerID string, t protocol.Task) {
	h.toTask(ownerID, t.ID, protocol.ClientMessage{Type: "task", Task: &t})
	if h.store.InboxHolds(t.ID) { // a new answer, one seen by speaking again, or a new title
		h.inboxChanged(ownerID)
	}
}

func (h *hub) moveTask(ownerID, taskID, state string) error {
	if protocol.TaskFinished(state) { // an approval left open would come back live when the task reopens
		if err := h.closeApprovals(ownerID, taskID, protocol.ApprovalEnded); err != nil {
			return err
		}
	}
	t, err := h.store.SetTaskState(taskID, state)
	if err != nil {
		return err
	}
	if protocol.TaskFinished(state) {
		h.turnClosed(ownerID, taskID, false)
	}
	h.publishTask(ownerID, t)
	if protocol.TaskFinished(state) && h.store.DigestTask(taskID) { // cancelled: the note must stop saying it is being read
		h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: t.AgentID})
	}
	return nil
}

// closeApprovals records approval.closed for each approval of the task still open.
func (h *hub) closeApprovals(ownerID, taskID, reason string) error {
	ids, err := h.store.OpenApprovalIDs(taskID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := h.record(ownerID, taskID, "server", "approval.closed", map[string]string{"id": id, "reason": reason}); err != nil {
			return err
		}
	}
	return nil
}

func (h *hub) record(ownerID, taskID, source, typ string, payload any) error {
	_, err := h.recordState(ownerID, taskID, source, typ, payload, "")
	return err
}

// recordState stores the event and the task state (if state is set) in one go and sends the event. The caller sends the changed task.
func (h *hub) recordState(ownerID, taskID, source, typ string, payload any, state string) (protocol.Task, error) {
	raw, ok := payload.(json.RawMessage)
	if !ok {
		raw, _ = json.Marshal(payload)
	}
	e, t, err := h.store.AddEventWithState(taskID, source, typ, raw, state)
	if err != nil {
		return t, err
	}
	if h.sign != nil {
		e = h.sign(e)
	}
	h.toTask(ownerID, taskID, protocol.ClientMessage{Type: "event", Event: &e})
	return t, nil
}

func (h *hub) attachClient(p *peer, ownerID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.clients[p] = ownerID
}

func (h *hub) detachClient(p *peer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.clients, p)
}

func (h *hub) onAgentMessage(p *peer, a store.AgentAuth, raw []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.agents[a.ID] != p { // late message from a replaced or released connection
		return
	}
	// store even while shutting down (h.closing): keeps the reply sent just before the disconnect; the DB closes after all connections end
	if err := h.handleAgentMessage(a, raw); err != nil {
		log.Printf("agent %s message: %v", a.ID, err)
	}
}

func (h *hub) handleAgentMessage(a store.AgentAuth, raw []byte) error {
	msg, payload, problem := protocol.CheckAgentMessage(raw)
	if problem != "" {
		h.toAgent(a.ID, protocol.ServerMessage{Type: "error", Reason: "invalid message: " + problem})
		return nil
	}
	switch msg.Type {
	case "model.auth":
		return h.recordModelAuth(a, msg)
	case "status":
		if msg.State == protocol.AgentIdle {
			h.agentIdle(a)
		}
		if err := h.publishAgent(a.OwnerID, a.ID, msg.State); err != nil {
			return err
		}
		if msg.State == protocol.AgentIdle {
			h.settleLeftovers(a.ID)
		}
		return nil
	case "hello":
		info, ok := agentInfo(msg)
		if !ok {
			h.toAgent(a.ID, protocol.ServerMessage{Type: "error", Reason: "invalid hello"})
			return nil
		}
		ag, err := h.store.SetAgentInfo(a.ID, info)
		if err != nil {
			return err
		}
		h.toClients(a.OwnerID, protocol.ClientMessage{Type: "agent", Agent: &ag})
		if len(msg.Features) > 0 {
			return h.learnFeatures(a, append(h.knownFeatures(a.ID, msg.Features), protocol.FeatureDeclared)...)
		}
		return nil
	case "report":
		kind := ""
		if ag, err := h.store.Agent(a.ID); err == nil && ag.Info != nil {
			kind = ag.Info.Kind
		}
		normalized, feat, err := report.Normalize(msg.Report, kind, time.Now())
		if err != nil {
			h.toAgent(a.ID, protocol.ServerMessage{Type: "error", Reason: "invalid report: " + err.Error()})
			return nil
		}
		if err := h.store.SaveReport(a.ID, normalized); err != nil {
			return err
		}
		h.toClients(a.OwnerID, protocol.ClientMessage{Type: "report", AgentID: a.ID, Report: normalized})
		feats := []string{protocol.FeatureReport}
		if feat.Routines {
			feats = append(feats, protocol.FeatureRoutines)
		}
		if feat.Costs {
			feats = append(feats, protocol.FeatureCosts)
		}
		return h.learnFeatures(a, feats...)
	case "routine.run":
		if err := h.store.LearnRoutine(a.ID, msg.Routine, msg.RoutineName, cmp.Or(msg.At, time.Now().UnixMilli())); err != nil {
			return err
		}
		if err := h.learnFeatures(a, protocol.FeatureRoutines); err != nil {
			return err
		}
		return h.routineRun(a, msg)
	case "room.create", "room.rename":
		return h.agentRoom(a, msg)
	case "ui.put", "ui.remove", "ui.layout", "ui.list", "ui.versions", "ui.view", "ui.revert", "ui.part.put", "ui.part.remove", "ui.template", "data.put", "data.remove", "note.add", "note.find":
		if msg.Type == "ui.put" || msg.Type == "ui.template" || msg.Type == "ui.part.put" || msg.Type == "data.put" {
			if err := h.learnFeatures(a, protocol.FeatureUI); err != nil {
				return err
			}
		}
		return h.agentUI(a, msg)
	}

	task, err := h.store.Task(msg.Task)
	exists := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}

	if msg.Type == "task.open" {
		if exists {
			h.toAgent(a.ID, protocol.ServerMessage{Type: "error", Reason: "task id already exists"})
			return nil
		}
		t, err := h.store.CreateTask(a.OwnerID, a.ID, msg.Title, store.NewTask{ID: msg.Task})
		if err != nil {
			return err
		}
		h.publishTask(a.OwnerID, t.Task)
		return nil
	}

	if !exists || task.AgentID != a.ID {
		h.toAgent(a.ID, protocol.ServerMessage{Type: "error", Reason: "unknown task " + msg.Task})
		return nil
	}
	if protocol.TaskFinished(task.State) {
		h.heardAfterEnd(task.ID, msg)
	}
	if msg.Type == "task.title" {
		title, ok := protocol.CleanTitle(msg.Title)
		if !ok {
			h.toAgent(a.ID, protocol.ServerMessage{Type: "error", Reason: "invalid title"})
			return nil
		}
		return h.retitle(a.OwnerID, task.ID, title, store.TitleAgent)
	}
	if msg.Type == "draft" { // a draft being typed is only streamed to screens, not stored
		h.toTask(a.OwnerID, task.ID, protocol.ClientMessage{Type: "draft", TaskID: task.ID, Text: msg.Text})
		return nil
	}
	if msg.Type == "reaction" {
		target := h.store.LastUserEvent(task.ID)
		if target == 0 {
			h.toAgent(a.ID, protocol.ServerMessage{Type: "error", Reason: "reaction: no user message in " + msg.Task})
			return nil
		}
		if len(msg.Emoji) > 16 {
			h.toAgent(a.ID, protocol.ServerMessage{Type: "error", Reason: "reaction: emoji is longer than 16 bytes"})
			return nil
		}
		return h.record(a.OwnerID, task.ID, "agent", "reaction", map[string]any{"target": target, "emoji": msg.Emoji, "on": true})
	}
	if msg.Type == "approval.closed" {
		return h.agentClosedApproval(a.OwnerID, task, msg)
	}
	if msg.Type == "approval" && msg.ID != "" {
		dup, err := h.store.SameApprovalPending(task.ID, msg.ID, payload)
		if err != nil || dup {
			return err
		}
	}
	if msg.Type == "approval" && !protocol.TaskFinished(task.State) && h.store.TaskHidden(task.ID) && h.store.ScreenOfTask(task.ID) == "" {
		if err := h.store.UnhideTask(task.ID); err != nil { // a quiet task the agent needs an answer in
			return err
		}
		h.publishTask(a.OwnerID, task.Task)
	}
	next := ""
	if !protocol.TaskFinished(task.State) {
		switch msg.Type {
		case "approval":
			next = protocol.TaskWaiting
		case "task.end":
			next = msg.Result
		}
	}
	moved, err := h.recordState(a.OwnerID, task.ID, "agent", msg.Type, payload, next)
	if err == nil && msg.Type == "approval" && protocol.TaskFinished(task.State) { // late for a finished task: nobody can answer it
		err = h.closeApprovals(a.OwnerID, task.ID, protocol.ApprovalEnded)
	}
	if err == nil && next == "" && msg.Type == "message" && (task.State == protocol.TaskDone || task.State == protocol.TaskFailed) && h.store.InboxHolds(task.ID) {
		h.inboxChanged(a.OwnerID)
	}
	if err != nil || next == "" {
		return err
	}
	if msg.Type == "task.end" {
		h.turnClosed(a.OwnerID, task.ID, true)
	}
	h.publishTask(a.OwnerID, moved)
	switch msg.Type {
	case "approval":
		h.notify(a, task.ID, approvalPushBody(msg), approvalFallback, "approval", false)
	case "task.end":
		if err := h.digestEnded(a.OwnerID, a.ID, task.ID); err != nil {
			return err
		}
		switch msg.Result {
		case protocol.TaskDone:
			h.notify(a, task.ID, asWritten(h.store.LastAgentText(task.ID)), answerFallback, "task.done", false)
		case protocol.TaskFailed: // the last message is often a raw error
			h.notify(a, task.ID, taskFailedText, taskFailedText, "task.failed", false)
		}
	}
	return nil
}

// agentClosedApproval records that the agent stopped waiting on an approval (its time limit passed, or it moved on).
// Ignored if that approval is already closed. A waiting task with nothing left to answer goes back to running.
func (h *hub) agentClosedApproval(ownerID string, task store.OwnedTask, msg protocol.AgentMessage) error {
	ids, err := h.store.OpenApprovalIDs(task.ID)
	if err != nil || !slices.Contains(ids, msg.ID) {
		return err
	}
	reason := msg.Reason
	if reason != protocol.ApprovalExpired {
		reason = protocol.ApprovalWithdrawn
	}
	if err := h.record(ownerID, task.ID, "agent", "approval.closed", map[string]string{"id": msg.ID, "reason": reason}); err != nil {
		return err
	}
	if task.State == protocol.TaskWaiting && h.store.UnansweredApprovals(task.ID) == 0 {
		return h.moveTask(ownerID, task.ID, protocol.TaskRunning)
	}
	return nil
}

// agentFeatureNames are the agent feature names the server understands. Every name the app reads from agent.features must be here.
var agentFeatureNames = []string{
	protocol.FeatureModelCheck,
	protocol.FeatureRoutines, protocol.FeatureCosts, protocol.FeatureUI, protocol.FeatureReport, protocol.FeatureDeclared,
	protocol.FeatureRunRoutine, protocol.FeatureDataRefresh, protocol.FeatureSensorNetwork, protocol.FeatureSensorDisk,
	protocol.FeatureSensorSystem, protocol.FeatureManageRoutines,
}

const (
	maxHelloFeatures   = 64
	maxHelloFeatureLen = 64
)

// knownFeatures keeps only the names the server knows from hello's features. Anything dropped is logged once per agent.
func (h *hub) knownFeatures(agentID string, feats []string) []string {
	var out, dropped []string
	for i, f := range feats {
		if i < maxHelloFeatures && len(f) <= maxHelloFeatureLen && slices.Contains(agentFeatureNames, f) {
			out = append(out, f)
		} else {
			dropped = append(dropped, f)
		}
	}
	if len(dropped) > 0 && !h.featureWarned[agentID] {
		if h.featureWarned == nil {
			h.featureWarned = map[string]bool{}
		}
		h.featureWarned[agentID] = true
		log.Printf("agent %s hello: dropping %d unknown feature names (first name %.64q)", agentID, len(dropped), dropped[0])
	}
	return out
}

// learnFeatures records features inferred from received messages and, if a new one is learned, resends the agent to screens.
// Agents need not declare their features. The app hides screens for missing features.
func (h *hub) learnFeatures(a store.AgentAuth, feats ...string) error {
	if len(feats) == 0 {
		return nil
	}
	changed, ag, err := h.store.AddAgentFeatures(a.ID, feats...)
	if err != nil {
		return err
	}
	if changed {
		h.toClients(a.OwnerID, protocol.ClientMessage{Type: "agent", Agent: &ag})
	}
	return nil
}

// retitle changes the title and, if it changed, notifies the screens.
func (h *hub) retitle(ownerID, taskID, title, source string) error {
	changed, err := h.store.SetTaskTitle(taskID, title, source)
	if err != nil || !changed {
		return err
	}
	t, err := h.store.Task(taskID)
	if err == nil {
		h.publishTask(ownerID, t.Task)
	}
	return err
}

// RenameTask is the user renaming a conversation. Titles the agent sends afterwards are ignored.
func (h *hub) RenameTask(ownerID, taskID, title string) (protocol.Task, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, err := h.ownedTask(ownerID, taskID); err != nil {
		return protocol.Task{}, err
	}
	clean, ok := protocol.CleanTitle(title)
	if !ok {
		return protocol.Task{}, reject(http.StatusBadRequest, "title must be 1-80 characters")
	}
	if err := h.retitle(ownerID, taskID, clean, store.TitleUser); err != nil {
		return protocol.Task{}, err
	}
	t, err := h.store.Task(taskID)
	return t.Task, err
}

// agentRoom is an agent creating its own room or renaming its own room. It cannot touch other rooms.
func (h *hub) agentRoom(a store.AgentAuth, msg protocol.AgentMessage) error {
	name := roomName(msg.Name)
	if name == "" {
		return nil
	}
	var room protocol.Room
	var err error
	if msg.Type == "room.create" {
		ids, _ := routineIDs(msg.Routines, msg.Routine)
		room, err = h.store.CreateRoom(a.OwnerID, name, a.ID, ids)
	} else {
		r, owner, gerr := h.store.Room(msg.ID)
		if gerr != nil || owner != a.OwnerID || r.AgentID != a.ID {
			h.toAgent(a.ID, protocol.ServerMessage{Type: "error", Reason: "unknown room " + msg.ID})
			return nil
		}
		room, err = h.store.RenameRoom(r.ID, name)
	}
	if err == nil {
		h.toRoom(a.OwnerID, room)
	}
	return err
}

func (h *hub) ownedTask(ownerID, taskID string) (store.OwnedTask, error) {
	t, err := h.store.Task(taskID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && t.OwnerID != ownerID) {
		return t, reject(http.StatusNotFound, "task not found")
	}
	return t, err
}

func (h *hub) requireOnline(agentID string) error {
	if h.agents[agentID] == nil {
		return reject(http.StatusConflict, "agent is offline")
	}
	return nil
}

func (h *hub) StartTask(ownerID, agentID, text, lang string, atts []protocol.Attachment) (protocol.Task, error) {
	return h.startTask(ownerID, agentID, text, lang, atts, startOpts{})
}

// StartQuietTask starts a task that no list, screen or notification shows, for actions taken on a screen (a checklist tick).
// The task surfaces only if the agent asks for approval.
func (h *hub) StartQuietTask(ownerID, agentID, text, lang string, atts []protocol.Attachment) (protocol.Task, error) {
	return h.startTask(ownerID, agentID, text, lang, atts, startOpts{hidden: true, quiet: true})
}

// withFiles attaches files to the post record kept for the screen.
func withFiles(payload map[string]any, atts []protocol.Attachment) map[string]any {
	if len(atts) > 0 {
		payload["attachments"] = atts
	}
	return payload
}

// titleOf is the conversation title. If there is no text, the first file name.
func titleOf(text string, atts []protocol.Attachment) string {
	if text == "" && len(atts) > 0 {
		text = atts[0].Name
	}
	r := []rune(text)
	if len(r) > 80 {
		r = r[:80]
	}
	return string(r)
}

// StartTaskIn puts a task in room roomID. With an empty string, no room. lang is the app language (ko, en); unknown values are dropped.
// With by set, a room member called the owner's (ownerID) agent. The task is the owner's and records who called.
func (h *hub) StartTaskIn(ownerID, agentID, roomID, text, lang string, atts []protocol.Attachment, by string, drafts bool, idem *store.IdemClaim) (protocol.Task, error) {
	return h.startTask(ownerID, agentID, text, lang, atts, startOpts{roomID: roomID, by: by, drafts: drafts && by == "", idem: idem})
}

// startOpts: roomID and by as in StartTaskIn; hidden keeps the task out of lists, quiet tells the agent nobody reads it;
// screen ties the task to that screen (its chat).
type startOpts struct {
	roomID, by, screen string
	agentText          string // what the agent gets instead of text (the stored post stays text)
	hidden, quiet      bool
	via                *protocol.TaskVia // the screen entry that sent text (tasks.via)
	drafts             bool              // tasks.draft
	note               string            // notes.ask: ref of the note this conversation may read
	idem               *store.IdemClaim  // the request's key, settled with the task
}

// StartTaskVia starts a task from a screen entry. A malformed via is dropped and the task still starts;
// a kept one gets the screen's title from the server, never the client's. quiet as in StartQuietTask.
func (h *hub) StartTaskVia(ownerID, agentID, text, lang string, atts []protocol.Attachment, quiet bool, via *protocol.TaskVia, drafts bool, note string, idem *store.IdemClaim) (protocol.Task, error) {
	if via != nil && (!slices.Contains(protocol.TaskViaKinds, via.Kind) || !uicatalog.ValidBundleName(via.Screen)) {
		via = nil
	}
	if via != nil {
		via.Title = h.store.ScreenTitle(agentID, via.Screen) // outside the hub lock: one row read
	}
	return h.startTask(ownerID, agentID, text, lang, atts, startOpts{hidden: quiet, quiet: quiet, via: via, drafts: drafts && !quiet, note: note, idem: idem})
}

func (h *hub) startTask(ownerID, agentID, text, lang string, atts []protocol.Attachment, o startOpts) (protocol.Task, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.startTaskLocked(ownerID, agentID, text, lang, atts, o)
}

func (h *hub) startTaskLocked(ownerID, agentID, text, lang string, atts []protocol.Attachment, o startOpts) (protocol.Task, error) {
	roomID, by := o.roomID, o.by
	if !h.store.AgentOwnedBy(agentID, ownerID) {
		return protocol.Task{}, reject(http.StatusNotFound, "agent not found")
	}
	if err := h.requireOnline(agentID); err != nil {
		return protocol.Task{}, err
	}
	taskID := uuid.NewString()
	if err := h.attach(taskID, atts); err != nil { // reject before creating the task
		return protocol.Task{}, err
	}
	t, err := h.store.CreateTask(ownerID, agentID, titleOf(text, atts), store.NewTask{ID: taskID, RoomID: roomID, AskedBy: by, Hidden: o.hidden, Via: o.via, Idem: o.idem})
	if err != nil {
		h.detach(taskID, atts)
		return protocol.Task{}, err
	}
	if o.drafts {
		if err := h.store.SetTaskDrafts(ownerID, t.ID, true); err != nil {
			return h.failStart(ownerID, t.ID, lang, atts, err)
		}
	}
	if lang != "ko" && lang != "en" {
		lang = ""
	}
	if o.note != "" {
		if err := h.grantNote(ownerID, agentID, t.ID, o.note); err != nil {
			return h.failStart(ownerID, t.ID, lang, atts, err)
		}
	}
	if o.screen != "" {
		if err := h.store.TieScreenTask(ownerID, agentID, o.screen, t.ID); err != nil {
			return h.failStart(ownerID, t.ID, lang, atts, err)
		}
	}
	h.publishTask(ownerID, t.Task)
	start := map[string]any{"text": text}
	if o.via != nil {
		start["via"] = o.via
	}
	if err := h.record(ownerID, t.ID, "user", "task.start", h.writtenBy(withFiles(start, atts), by)); err != nil {
		return h.failStart(ownerID, t.ID, lang, atts, err)
	}
	var context string
	if roomID != "" {
		context = h.roomContext(ownerID, roomID)
	}
	var via string
	if o.via != nil {
		via = o.via.Kind // the words go as sent; where they came from is a field an agent may ignore
	}
	h.toAgent(agentID, h.askedBy(protocol.ServerMessage{Type: "task.start", Task: t.ID, Text: cmp.Or(o.agentText, text), Context: context, Lang: lang, Attachments: atts, Quiet: o.quiet, Via: via}, by))
	return t.Task, nil
}

// startFailed is what the app shows in a task that was made but never reached its agent.
var startFailed = map[string]string{
	"ko": "서버가 이 요청을 저장하지 못해 에이전트에게 보내지 않았어요. 다시 보내 주세요.",
	"en": "The server could not save this request, so it was not sent to the agent. Please send it again.",
}

// failStart closes a task made but not started (its key is already settled) as failed, with the reason as a server message.
// The caller answers with the failed task, so the same key gets it back. Only if closing fails too is cause returned.
func (h *hub) failStart(ownerID, taskID, lang string, atts []protocol.Attachment, cause error) (protocol.Task, error) {
	log.Printf("task %s not started: %v", taskID, cause)
	h.detach(taskID, atts)
	t, err := h.recordState(ownerID, taskID, "server", "message", map[string]string{"text": startFailed[cmp.Or(lang, "ko")]}, protocol.TaskFailed)
	if err != nil {
		return protocol.Task{}, cause
	}
	h.publishTask(ownerID, t)
	return t, nil
}

// With a nonzero quoteID, SendMessage quotes that event's post. The server finds the quoted text.
// With a nonzero editID, it records that message of mine as edited and sends the agent the edited text along with the original.
// With by set, a room member (agent role) continued the owner's task. Members cannot edit.
func (h *hub) SendMessage(ownerID, taskID, text string, quoteID, editID int64, atts []protocol.Attachment, by string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sendMessage(ownerID, taskID, text, "", quoteID, editID, atts, by)
}

// sendMessage stores text; the agent gets agentText instead when it is set.
func (h *hub) sendMessage(ownerID, taskID, text, agentText string, quoteID, editID int64, atts []protocol.Attachment, by string) error {
	t, err := h.ownedTask(ownerID, taskID)
	if err != nil {
		return err
	}
	if err := h.requireOnline(t.AgentID); err != nil {
		return err
	}
	var context string
	if t.RoutineID != "" {
		if first, spoke := h.store.FirstAgentText(taskID); !spoke {
			context = first
		}
	}
	payload := map[string]any{"text": text}
	if protocol.TaskFinished(t.State) && !h.isUnsettled(taskID) { // else the agent may still answer the words before: the turn goes on
		payload["reopened"] = true // where a new turn starts (store.TurnAskers)
	}
	var quote string
	if quoteID != 0 {
		_, quoted, ok := h.store.EventText(taskID, quoteID)
		if !ok || quoted == "" {
			return reject(http.StatusBadRequest, "quoted message not found in this task")
		}
		quoted = clipQuote(quoted)
		quote = quoted
		payload["quote"] = map[string]any{"id": quoteID, "text": quoted}
	}
	var edit *protocol.EditInfo
	if editID != 0 && by != "" {
		return reject(http.StatusForbidden, "members cannot edit messages")
	}
	if editID != 0 {
		typ, original, ok := h.store.EventText(taskID, editID)
		if !ok || (typ != "user_message" && typ != "task.start") {
			return reject(http.StatusBadRequest, "edited message not found in this task")
		}
		if text == "" {
			return reject(http.StatusBadRequest, "edited text is empty")
		}
		payload["edit"] = map[string]any{"id": editID}
		quote = original
		edit = &protocol.EditInfo{ID: editID, Original: original}
	}
	if err := h.attach(taskID, atts); err != nil {
		return err
	}
	if err := h.record(ownerID, taskID, "user", "user_message", h.writtenBy(withFiles(payload, atts), by)); err != nil {
		h.detach(taskID, atts)
		return err
	}
	if protocol.TaskFinished(t.State) { // talking to a finished task reopens it
		if err := h.moveTask(ownerID, taskID, protocol.TaskRunning); err != nil {
			return err
		}
	}
	h.toAgent(t.AgentID, h.askedBy(protocol.ServerMessage{Type: "user_message", Task: taskID, Text: cmp.Or(agentText, text), Context: context, Quote: quote, Edit: edit, Attachments: atts}, by))
	if by == "" { // a member cannot answer the owner's approvals
		if err := h.refuseApprovals(t, taskID); err != nil { // the message is already sent: an error here would make the person send it twice
			log.Printf("refuse approvals of task %s: %v", taskID, err)
		}
	}
	return nil
}

// attach binds a human post's attachments to the task. 400, same as room posts, if a file is already attached to another post.
func (h *hub) attach(taskID string, atts []protocol.Attachment) error {
	err := h.store.AttachUploads(taskID, atts)
	if errors.Is(err, store.ErrUploadUsed) {
		return reject(http.StatusBadRequest, "attachment already used in another message")
	}
	return err
}

// detach undoes attach when the post could not be saved, so the same file can be sent again.
func (h *hub) detach(taskID string, atts []protocol.Attachment) {
	if err := h.store.DetachUploads(taskID, atts); err != nil {
		log.Printf("detach uploads %s: %v", taskID, err)
	}
}

// askedBy tells the agent who called when a member did. Empty for the owner.
func (h *hub) askedBy(m protocol.ServerMessage, by string) protocol.ServerMessage {
	if by != "" {
		m.AskedBy, m.AskedByName = by, h.store.OwnerName(by)
	}
	return m
}

// writtenBy adds the author to a message written by a member. The app shows the name above the bubble.
func (h *hub) writtenBy(payload map[string]any, by string) map[string]any {
	if by != "" {
		payload["by"] = by
		payload["byName"] = h.store.OwnerName(by)
	}
	return payload
}

// HideTask removes a finished conversation from the list. If in progress, it must be stopped first.
func (h *hub) HideTask(ownerID, taskID string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	t, err := h.ownedTask(ownerID, taskID)
	if err != nil {
		return err
	}
	if !protocol.TaskFinished(t.State) {
		return reject(http.StatusConflict, "진행 중인 대화는 멈춘 뒤에 지울 수 있어요")
	}
	if err := h.dropChatDrafts(t.AgentID, taskID); err != nil {
		return err
	}
	audience := h.audience(ownerID, taskID) // after deletion it leaves the room posts and cannot be found
	if err := h.store.HideTask(taskID); err != nil {
		return err
	}
	msg := protocol.ClientMessage{Type: "task.removed", Task: &t.Task}
	h.toClients(ownerID, msg)
	h.inboxChanged(ownerID)
	h.toClients(ownerID, protocol.ClientMessage{Type: "ui", AgentID: t.AgentID}) // its previews went with it
	for _, m := range audience {
		h.toClients(m, msg)
	}
	return nil
}

var reactable = map[string]bool{"task.start": true, "user_message": true, "message": true}

// React turns a message reaction on or off. Off if already on. Returns the state after the change.
func (h *hub) React(ownerID, taskID string, target int64, emoji string) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, err := h.ownedTask(ownerID, taskID); err != nil {
		return false, err
	}
	if err := validEmoji(emoji); err != nil {
		return false, err
	}
	typ, _, ok := h.store.EventText(taskID, target)
	if !ok || !reactable[typ] {
		return false, reject(http.StatusNotFound, "message not found in this task")
	}
	on := !h.store.ReactionOn(taskID, target, emoji)
	return on, h.record(ownerID, taskID, "user", "reaction", map[string]any{"target": target, "emoji": emoji, "on": on})
}

func (h *hub) AnswerApproval(ownerID, taskID, approvalID, choice string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	t, err := h.ownedTask(ownerID, taskID)
	if err != nil {
		return err
	}
	pending, err := h.store.OpenApprovals(ownerID)
	if err != nil {
		return err
	}
	var options []string
	found := false
	for _, e := range pending {
		var p struct {
			ID      string   `json:"id"`
			Options []string `json:"options"`
		}
		if e.TaskID == taskID && json.Unmarshal(e.Payload, &p) == nil && p.ID == approvalID {
			options, found = p.Options, true
			break
		}
	}
	if !found {
		return reject(http.StatusNotFound, "no pending approval with that id")
	}
	if !slices.Contains(options, choice) {
		return reject(http.StatusBadRequest, fmt.Sprintf("choice must be one of %v", options))
	}
	if err := h.requireOnline(t.AgentID); err != nil {
		return err
	}
	if err := h.record(ownerID, taskID, "user", "approval_result", map[string]string{"id": approvalID, "choice": choice}); err != nil {
		return err
	}
	if h.store.UnansweredApprovals(taskID) == 0 { // if approvals still await an answer, keep waiting so it does not vanish from the list
		if err := h.moveTask(ownerID, taskID, protocol.TaskRunning); err != nil {
			return err
		}
	}
	h.toAgent(t.AgentID, protocol.ServerMessage{Type: "approval_result", Task: taskID, ID: approvalID, Choice: choice})
	return nil
}

// refusalLabel matches the whole label: "Don't reject, continue" or "Reject PR" must never be picked for the person.
var refusalLabel = regexp.MustCompile(`(?i)^(거절|거부|거절하기|거부하기|아니요|아니오|deny|reject|decline|no|don['’]?t allow)$`)

// refusalOf is the option that refuses this one request, "" if the agent offers none. The app follows the same rule (approvalTalk.ts refusalOf).
func refusalOf(options []string) string {
	for _, o := range options {
		if refusalLabel.MatchString(strings.TrimSpace(o)) {
			return o
		}
	}
	return ""
}

// refuseApprovals answers the task's open permission requests with their refusal: the owner spoke instead of answering, and words never allow.
// Questions (kind "choice") and requests without a refusal stay open. The agent hears the refusal after the message,
// since the Hermes bridge replaces a parked run on the message itself. Caller holds h.mu.
func (h *hub) refuseApprovals(t store.OwnedTask, taskID string) error {
	open, err := h.store.TaskApprovals(taskID)
	if err != nil {
		return err
	}
	refused := false
	for _, e := range open {
		var p struct {
			ID, Kind string
			Options  []string
		}
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			return err
		}
		choice := refusalOf(p.Options)
		if p.Kind == "choice" || choice == "" {
			continue
		}
		if err := h.record(t.OwnerID, taskID, "user", "approval_result", map[string]string{"id": p.ID, "choice": choice}); err != nil {
			return err
		}
		h.toAgent(t.AgentID, protocol.ServerMessage{Type: "approval_result", Task: taskID, ID: p.ID, Choice: choice})
		refused = true
	}
	if refused && t.State == protocol.TaskWaiting && h.store.UnansweredApprovals(taskID) == 0 {
		return h.moveTask(t.OwnerID, taskID, protocol.TaskRunning)
	}
	return nil
}

func (h *hub) CancelTask(ownerID, taskID string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	t, err := h.ownedTask(ownerID, taskID)
	if err != nil {
		return err
	}
	if protocol.TaskFinished(t.State) {
		return reject(http.StatusConflict, "task is finished")
	}
	return h.cancelTask(ownerID, t.AgentID, taskID)
}

// cancelTask records the person's cancel, ends the task and tells the agent. Caller holds h.mu and checked the task is open.
func (h *hub) cancelTask(ownerID, agentID, taskID string) error {
	if err := h.record(ownerID, taskID, "user", "cancel", struct{}{}); err != nil {
		return err
	}
	if err := h.moveTask(ownerID, taskID, protocol.TaskCancelled); err != nil {
		return err
	}
	h.toAgent(agentID, protocol.ServerMessage{Type: "cancel", Task: taskID})
	return nil
}

// closeAll drops all connections on shutdown.
func (h *hub) closeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closing = true
	if h.leftover != nil {
		h.leftover.Stop()
	}
	for id, t := range h.gone {
		t.Stop()
		delete(h.gone, id)
	}
	for _, p := range h.agents {
		p.close(websocket.StatusGoingAway, "server shutdown")
	}
	for p := range h.clients {
		p.close(websocket.StatusGoingAway, "server shutdown")
	}
}

// agentInfo extracts kind and model from hello. Rejects if length or count overflows.
func agentInfo(m protocol.AgentMessage) (protocol.AgentInfo, bool) {
	if len(m.Kind) > 40 || len(m.Version) > 40 || len(m.Models) > 10 {
		return protocol.AgentInfo{}, false
	}
	for _, x := range m.Models {
		if x.Role == "" || x.Name == "" || len(x.Role) > 30 || len(x.Name) > 80 {
			return protocol.AgentInfo{}, false
		}
	}
	return protocol.AgentInfo{Kind: m.Kind, Version: m.Version, Models: m.Models}, true
}
