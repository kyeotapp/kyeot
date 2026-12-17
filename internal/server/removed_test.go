package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/store"
	"github.com/kyeotapp/kyeot/internal/testlimit"
)

func removedCall(t *testing.T, srv *Server, method, path, token, body string, out any) int {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if out != nil {
		json.Unmarshal(rec.Body.Bytes(), out)
	}
	return rec.Code
}

type removedRow struct {
	ID    string `json:"id"`
	Tasks int    `json:"tasks"`
	Local bool   `json:"local"`
}

func TestRemovedAgentsAreOnlyTheRequester(t *testing.T) {
	srv := newLocal(t)
	ownerB, tokenB, err := srv.store.CreateOwner("B")
	if err != nil {
		t.Fatal(err)
	}
	mine, oldToken, _ := srv.store.CreateAgent(store.Owner, "Mine")
	theirs, _, _ := srv.store.CreateAgent(ownerB, "Theirs")
	if _, err := srv.store.CreateTask(store.Owner, mine.ID, "talk", store.NewTask{}); err != nil {
		t.Fatal(err)
	}
	if code := removedCall(t, srv, "DELETE", "/api/agents/"+mine.ID, testOwner, "", nil); code != 204 {
		t.Fatalf("unlink: %d", code)
	}
	if code := removedCall(t, srv, "DELETE", "/api/agents/"+theirs.ID, tokenB, "", nil); code != 204 {
		t.Fatalf("unlink B: %d", code)
	}

	var a, b []removedRow
	removedCall(t, srv, "GET", "/api/agents/removed", testOwner, "", &a)
	removedCall(t, srv, "GET", "/api/agents/removed", tokenB, "", &b)
	if len(a) != 1 || a[0].ID != mine.ID || a[0].Tasks != 1 || a[0].Local {
		t.Fatalf("owner list: %+v", a)
	}
	if len(b) != 1 || b[0].ID != theirs.ID {
		t.Fatalf("user 2 list: %+v", b)
	}

	if code := removedCall(t, srv, "POST", "/api/agents/"+mine.ID+"/restore", tokenB, "", nil); code != 404 {
		t.Fatalf("user 2 restoring the owner's agent: %d", code)
	}
	if code := removedCall(t, srv, "POST", "/api/agents/"+theirs.ID+"/restore", testOwner, "", nil); code != 404 {
		t.Fatalf("server owner restoring user 2's agent: %d", code)
	}
	if removed, _ := srv.store.AgentRemoved(theirs.ID); !removed {
		t.Fatal("user 2's agent came back for the server owner")
	}

	var got restoredAgent
	if code := removedCall(t, srv, "POST", "/api/agents/"+mine.ID+"/restore", testOwner, "", &got); code != 200 || got.Agent.ID != mine.ID || len(got.Code) != 6 || got.Local {
		t.Fatalf("restore: %d %+v", code, got)
	}
	if removed, _ := srv.store.AgentRemoved(mine.ID); removed {
		t.Fatal("removed_at should be cleared")
	}
	if _, err := srv.store.AgentByToken(oldToken); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("old token must stay invalid: %v", err)
	}
	if tasks, _ := srv.store.Tasks(store.Owner, mine.ID); len(tasks) != 1 {
		t.Fatalf("conversation should come back: %d", len(tasks))
	}
	var paired map[string]string
	if code := removedCall(t, srv, "POST", "/pair/agent", "", `{"code":"`+got.Code+`"}`, &paired); code != 200 {
		t.Fatalf("pair: %d %v", code, paired)
	}
	if ag, err := srv.store.AgentByToken(paired["token"]); err != nil || ag.ID != mine.ID {
		t.Fatalf("pairing code should attach the same agent: %v %v", ag, err)
	}
	if n := agentCount(t, srv); n != 1 {
		t.Fatalf("no new agent should be made: %d", n)
	}
	if code := removedCall(t, srv, "POST", "/api/agents/"+mine.ID+"/restore", testOwner, "", nil); code != 404 {
		t.Fatalf("restoring a live agent: %d", code)
	}
}

func TestRestoreLocalHermesAttachesAgain(t *testing.T) {
	srv := newLocal(t)
	f := setFakeLocal(t, srv)
	_, out := localCall(t, srv, "POST", "/api/local-hermes/connect", testOwner)
	id := out["agentId"].(string)
	<-f.started
	srv.hub.UnlinkAgent(store.Owner, id)

	var list []removedRow
	removedCall(t, srv, "GET", "/api/agents/removed", testOwner, "", &list)
	if len(list) != 1 || !list[0].Local {
		t.Fatalf("this computer's Hermes should be marked local: %+v", list)
	}
	var got restoredAgent
	if code := removedCall(t, srv, "POST", "/api/agents/"+id+"/restore", testOwner, "", &got); code != 200 || !got.Local || got.Code != "" {
		t.Fatalf("local restore: %d %+v", code, got)
	}
	token := <-f.started
	if a, err := srv.store.AgentByToken(token); err != nil || a.ID != id {
		t.Fatalf("adapter should start with the restored agent: %v", err)
	}
}

func TestPurgeRemovedDropsFilesAndCodes(t *testing.T) {
	srv := newLocal(t)
	a, _, _ := srv.store.CreateAgent(store.Owner, "Old")
	srv.hub.UnlinkAgent(store.Owner, a.ID)
	srv.purgeRemoved(time.Now())
	if removed, err := srv.store.AgentRemoved(a.ID); err != nil || !removed {
		t.Fatalf("fresh unlink must be kept: %v %v", removed, err)
	}
	srv.purgeRemoved(time.Now().Add(store.RemovedKeep + 1e9))
	if _, err := srv.store.AgentRemoved(a.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expired unlink should be purged: %v", err)
	}
	var list []removedRow
	removedCall(t, srv, "GET", "/api/agents/removed", testOwner, "", &list)
	if len(list) != 0 {
		t.Fatalf("purged agent listed: %+v", list)
	}
}

func TestRestoreSendsTasksBack(t *testing.T) {
	srv := newLocal(t)
	a, _, _ := srv.store.CreateAgent(store.Owner, "Mine")
	task, err := srv.store.CreateTask(store.Owner, a.ID, "talk", store.NewTask{})
	if err != nil {
		t.Fatal(err)
	}
	srv.hub.UnlinkAgent(store.Owner, a.ID)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), testlimit.Wait)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/client?token="+testOwner, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	if code := removedCall(t, srv, "POST", "/api/agents/"+a.ID+"/restore", testOwner, "", nil); code != 200 {
		t.Fatalf("restore: %d", code)
	}
	for {
		_, raw, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("no task message on restore: %v", err)
		}
		var m struct {
			Type string `json:"type"`
			Task *struct {
				ID string `json:"id"`
			} `json:"task"`
		}
		json.Unmarshal(raw, &m)
		if m.Type == "task" && m.Task != nil && m.Task.ID == task.ID {
			return
		}
	}
}

func TestPurgeRemovedNowIsOnlyTheOwnersUnlinkedAgent(t *testing.T) {
	srv := newLocal(t)
	ownerB, tokenB, err := srv.store.CreateOwner("B")
	if err != nil {
		t.Fatal(err)
	}
	mine, _, _ := srv.store.CreateAgent(store.Owner, "Mine")
	live, _, _ := srv.store.CreateAgent(store.Owner, "Live")
	theirs, _, _ := srv.store.CreateAgent(ownerB, "Theirs")
	task, err := srv.store.CreateTask(store.Owner, mine.ID, "talk", store.NewTask{})
	if err != nil {
		t.Fatal(err)
	}
	up, err := srv.store.CreateUpload(store.Owner, "a.txt", "text/plain", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.store.AttachUploads(task.ID, []protocol.Attachment{{ID: up.ID}}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(srv.uploadDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(srv.uploadDir(), up.ID)
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv.hub.UnlinkAgent(store.Owner, mine.ID)
	srv.hub.UnlinkAgent(ownerB, theirs.ID)
	code, _ := srv.pairs.issue(store.Owner, mine.ID)

	purge := func(id, token string) int {
		return removedCall(t, srv, "DELETE", "/api/agents/"+id+"/removed", token, "", nil)
	}
	if c := purge(mine.ID, tokenB); c != 404 {
		t.Fatalf("user 2 purging the owner's agent: %d", c)
	}
	if c := purge(theirs.ID, testOwner); c != 404 {
		t.Fatalf("server owner purging user 2's agent: %d", c)
	}
	if c := purge(live.ID, testOwner); c != 404 {
		t.Fatalf("purging a live agent: %d", c)
	}
	if c := purge(mine.ID, ""); c != 401 {
		t.Fatalf("no token: %d", c)
	}
	for _, id := range []string{mine.ID, theirs.ID} {
		if removed, err := srv.store.AgentRemoved(id); err != nil || !removed {
			t.Fatalf("refused purge touched %s: %v %v", id, removed, err)
		}
	}
	if _, err := srv.store.Agent(live.ID); err != nil {
		t.Fatalf("live agent: %v", err)
	}
	if _, err := srv.store.RevokeOwner(ownerB); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.store.PurgeRemovedAgent(ownerB, theirs.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("revoked owner purging: %v", err)
	}

	if c := purge(mine.ID, testOwner); c != 204 {
		t.Fatalf("purge: %d", c)
	}
	if _, err := srv.store.AgentRemoved(mine.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("agent should be gone: %v", err)
	}
	if _, err := srv.store.Task(task.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("conversation should be gone: %v", err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("attachment file should be deleted: %v", err)
	}
	if c := removedCall(t, srv, "POST", "/pair/agent", "", `{"code":"`+code+`"}`, nil); c == 200 {
		t.Fatal("pairing code of the purged agent still works")
	}
	var list []removedRow
	removedCall(t, srv, "GET", "/api/agents/removed", testOwner, "", &list)
	if len(list) != 0 {
		t.Fatalf("purged agent listed: %+v", list)
	}
	if c := purge(mine.ID, testOwner); c != 404 {
		t.Fatalf("second purge: %d", c)
	}
}

func TestPurgeLocalHermesDoesNotComeBackOnRestart(t *testing.T) {
	for _, asked := range []bool{true, false} {
		srv := newLocal(t)
		f := setFakeLocal(t, srv)
		_, out := localCall(t, srv, "POST", "/api/local-hermes/connect", testOwner)
		id := out["agentId"].(string)
		<-f.started
		srv.hub.UnlinkAgent(store.Owner, id)
		if asked {
			if c := removedCall(t, srv, "DELETE", "/api/agents/"+id+"/removed", testOwner, "", nil); c != 204 {
				t.Fatalf("purge: %d", c)
			}
		} else {
			srv.purgeRemoved(time.Now().Add(store.RemovedKeep + 1e9))
		}
		if _, err := os.Stat(f.path); !os.IsNotExist(err) {
			t.Fatalf("asked=%v: id file of the purged agent should be gone: %v", asked, err)
		}
		consented, err := srv.ResumeLocalHermes()
		if err != nil || consented {
			t.Fatalf("asked=%v: restart should wait for the app: consented %v, %v", asked, consented, err)
		}
		if n := agentCount(t, srv); n != 0 {
			t.Fatalf("asked=%v: restart made %d new agents", asked, n)
		}
	}
}
