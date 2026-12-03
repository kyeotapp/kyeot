package store

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

func TestPurgeRemovedAgentsDeletesOnlyExpired(t *testing.T) {
	s, _ := openFile(t)
	owner := s.OwnerID()
	add := func(name string) (string, string) {
		a, _, err := s.CreateAgent(owner, name)
		if err != nil {
			t.Fatal(err)
		}
		task, err := s.CreateTask(owner, a.ID, "talk", NewTask{})
		if err != nil {
			t.Fatal(err)
		}
		return a.ID, task.ID
	}
	old, oldTask := add("Old")
	recent, recentTask := add("Recent")
	live, liveTask := add("Live")

	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.AddEvent(oldTask, "user", "message", json.RawMessage(`{"text":"hi"}`))
	must(err)
	room, err := s.CreateRoom(owner, "Room", old, []string{"daily"})
	must(err)
	roomTask, err := s.CreateTask(owner, old, "in room", NewTask{RoomID: room.ID})
	must(err)
	msg, err := s.AddRoomMessage(room.ID, owner, "post", nil, nil)
	must(err)
	_, err = s.db.Exec(`INSERT INTO room_message_reactions (message_id, owner_id, emoji) VALUES (?, ?, '👍')`, msg, owner)
	must(err)
	up, err := s.CreateUpload(owner, "a.txt", "text/plain", 1)
	must(err)
	_, err = s.db.Exec(`UPDATE uploads SET task_id = ? WHERE id = ?`, oldTask, up.ID)
	must(err)
	_, err = s.PutScreen(old, "home", json.RawMessage(`{"title":"Home","blocks":[]}`))
	must(err)
	must(s.PutData(old, "d", json.RawMessage(`{"v":1}`), nil))
	for _, q := range []string{
		`INSERT INTO ui_parts (agent_id, part_id, version, spec, created_at) VALUES (?1, 'p', 1, '{}', 0)`,
		`INSERT INTO ui_layouts (agent_id, tabs, updated_at) VALUES (?1, '[]', 0)`,
		`INSERT INTO agent_routines (agent_id, routine_id, name, last_run_at) VALUES (?1, 'daily', 'Daily', 0)`,
		`INSERT INTO routine_history (agent_id, routine_id, run_id, at, status) VALUES (?1, 'daily', 'r1', 0, 'ok')`,
	} {
		_, err := s.db.Exec(q, old)
		must(err)
	}
	must(s.SetPinned(owner, ListTasks, oldTask, true))
	must(s.SetPinned(owner, ListRooms, room.ID, true))

	must(s.UnlinkAgent(old))
	must(s.UnlinkAgent(recent))
	day := int64(24 * 60 * 60 * 1000)
	_, err = s.db.Exec(`UPDATE agents SET removed_at = ? WHERE id = ?`, now()-31*day, old)
	must(err)

	p, err := s.PurgeRemovedAgents(now() - RemovedKeep.Milliseconds())
	must(err)
	if !slices.Equal(p.Agents, []string{old}) || !slices.Equal(p.Uploads, []string{up.ID}) {
		t.Fatalf("purged %+v", p)
	}
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		must(s.db.QueryRow(q, args...).Scan(&n))
		return n
	}
	for _, table := range []string{"agents"} {
		if count(`SELECT COUNT(*) FROM `+table+` WHERE id = ?`, old) != 0 {
			t.Fatalf("%s still has the purged agent", table)
		}
	}
	for _, table := range []string{"tasks", "rooms", "ui_screens", "ui_parts", "ui_layouts", "ui_data", "agent_routines", "routine_history"} {
		if n := count(`SELECT COUNT(*) FROM `+table+` WHERE agent_id = ?`, old); n != 0 {
			t.Fatalf("%s still has %d rows of the purged agent", table, n)
		}
	}
	for q, arg := range map[string]any{
		`SELECT COUNT(*) FROM events WHERE task_id = ?`:                    oldTask,
		`SELECT COUNT(*) FROM tasks WHERE id = ?`:                          roomTask.ID,
		`SELECT COUNT(*) FROM room_messages WHERE room_id = ?`:             room.ID,
		`SELECT COUNT(*) FROM room_routines WHERE room_id = ?`:             room.ID,
		`SELECT COUNT(*) FROM room_message_reactions WHERE message_id = ?`: msg,
		`SELECT COUNT(*) FROM uploads WHERE id = ?`:                        up.ID,
		`SELECT COUNT(*) FROM list_prefs WHERE target_id = ?`:              oldTask,
	} {
		if n := count(q, arg); n != 0 {
			t.Fatalf("%s: %d left", q, n)
		}
	}
	if count(`SELECT COUNT(*) FROM list_prefs WHERE target_id = ?`, room.ID) != 0 {
		t.Fatal("room pin left")
	}
	for _, id := range []string{recentTask, liveTask} {
		if count(`SELECT COUNT(*) FROM tasks WHERE id = ?`, id) != 1 {
			t.Fatalf("task %s of a kept agent was purged", id)
		}
	}
	if removed, err := s.AgentRemoved(recent); err != nil || !removed {
		t.Fatalf("recent unlinked agent must stay restorable: %v %v", removed, err)
	}
	if _, err := s.Agent(live); err != nil {
		t.Fatalf("live agent: %v", err)
	}
}

func TestRemovedAgentsPerOwnerAndRevoked(t *testing.T) {
	s, _ := openFile(t)
	me := s.OwnerID()
	other, _, err := s.CreateOwner("B")
	if err != nil {
		t.Fatal(err)
	}
	mine, _, _ := s.CreateAgent(me, "Mine")
	theirs, _, _ := s.CreateAgent(other, "Theirs")
	if _, err := s.CreateTask(me, mine.ID, "a", NewTask{}); err != nil {
		t.Fatal(err)
	}
	s.UnlinkAgent(mine.ID)
	s.UnlinkAgent(theirs.ID)

	list, err := s.RemovedAgents(me)
	if err != nil || len(list) != 1 || list[0].ID != mine.ID || list[0].Tasks != 1 || list[0].PurgeAt-list[0].RemovedAt != RemovedKeep.Milliseconds() {
		t.Fatalf("my removed list: %+v %v", list, err)
	}
	if s.RemovedAgentOwnedBy(theirs.ID, me) || !s.RemovedAgentOwnedBy(mine.ID, me) {
		t.Fatal("ownership check crosses owners")
	}
	if _, err := s.RestoreAgent(me, theirs.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("restoring another owner's agent: %v", err)
	}

	if _, err := s.RevokeOwner(other); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.RemovedAgents(other); len(list) != 0 {
		t.Fatalf("revoked owner still lists: %+v", list)
	}
	if s.RemovedAgentOwnedBy(theirs.ID, other) {
		t.Fatal("revoked owner passes the ownership check")
	}
	if _, err := s.RestoreAgent(other, theirs.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked owner restored: %v", err)
	}
}
