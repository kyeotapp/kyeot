package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/kyeotapp/kyeot/internal/decktest"
	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/testlimit"
	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

func template(t *testing.T, id string) uicatalog.Template {
	t.Helper()
	i := slices.IndexFunc(uicatalog.Templates(), func(x uicatalog.Template) bool { return x.ID == id })
	if i < 0 {
		t.Fatalf("no template %s", id)
	}
	return uicatalog.Templates()[i]
}

func specs(ui uiState) map[string]any {
	out := map[string]any{}
	for _, s := range ui.Screens {
		var v any
		json.Unmarshal(s.Spec, &v)
		out[s.ID] = v
	}
	return out
}

func TestAgentPlacesTemplateLikeTheApp(t *testing.T) {
	h := decktest.New(t)
	viaAgent := h.CreateAgent("Agent A")
	viaApp := h.CreateAgent("Agent B")
	c := h.ConnectClient()
	agent := h.StartFakeAgent(viaAgent.Token)
	h.WaitFor(c, "idle", decktest.AgentState(viaAgent.Agent.ID, "idle"))
	ctx, cancel := context.WithTimeout(context.Background(), testlimit.Wait)
	defer cancel()
	send := func(m map[string]any) protocol.ServerMessage {
		t.Helper()
		agent.Send(ctx, m)
		return recv(t, agent.Acks)
	}
	state := func(id string) (ui uiState) {
		h.API("GET", "/api/agents/"+id+"/ui", nil, &ui)
		return ui
	}

	var cat struct {
		Components map[string]any `json:"components"`
		Templates  []struct {
			ID     string   `json:"id"`
			Bundle string   `json:"bundle"`
			Sensor []string `json:"sensor"`
			Spec   any      `json:"spec"`
		} `json:"templates"`
	}
	if s := h.API("GET", "/ui/catalog", nil, &cat); s != http.StatusOK || cat.Components == nil {
		t.Fatalf("catalog: %d", s)
	}
	byID := map[string]int{}
	for i, x := range cat.Templates {
		byID[x.ID] = i
		if x.Spec != nil {
			t.Fatalf("the catalog lists templates without specs: %s", x.ID)
		}
	}
	if i, ok := byID["computer"]; !ok || len(cat.Templates[i].Sensor) == 0 {
		t.Fatalf("catalog lists the sensor template computer: %+v", cat.Templates)
	}
	if i, ok := byID["revenue"]; !ok || cat.Templates[i].Bundle != "revenue" {
		t.Fatalf("catalog names the bundle to fill: %+v", cat.Templates)
	}

	// the app's addTemplate: linked screens hidden, then the main screen off the tabs, each with template set
	tp := template(t, "reading")
	appBase := "/api/agents/" + viaApp.Agent.ID + "/ui/screens"
	for _, x := range tp.Screens {
		id := uicatalog.Origin(x)
		if s := h.API("POST", appBase+"?place=hidden", json.RawMessage(uicatalog.Stamped(x, id, id)), nil); s != http.StatusOK {
			t.Fatalf("app puts %s: %d", id, s)
		}
	}
	if s := h.API("POST", appBase+"?place=off", json.RawMessage(uicatalog.Stamped(tp.Spec, tp.ID, tp.ID)), nil); s != http.StatusOK {
		t.Fatalf("app puts reading: %d", s)
	}

	ack := send(map[string]any{"type": "ui.template", "id": "reading"})
	if !okAck(ack) || ack.ID != "reading" || ack.Reason != "" {
		t.Fatalf("agent places reading: %+v", ack)
	}
	a, b := state(viaAgent.Agent.ID), state(viaApp.Agent.ID)
	if !reflect.DeepEqual(specs(a), specs(b)) || len(a.Screens) != 1+len(tp.Screens) {
		t.Fatalf("the agent saves what the app saves:\nagent %v\napp   %v", specs(a), specs(b))
	}
	slices.Sort(a.Hidden)
	slices.Sort(b.Hidden)
	if !slices.Equal(a.Hidden, b.Hidden) || len(a.Hidden) != len(tp.Screens) {
		t.Fatalf("linked screens are hidden as the app hides them: %v %v", a.Hidden, b.Hidden)
	}
	if !slices.Equal(a.Tabs, []string{"reading"}) {
		t.Fatalf("place defaults to tab: %v", a.Tabs)
	}

	// again: the template is already there, so the same screens get a new version, not a copy
	if ack := send(map[string]any{"type": "ui.template", "id": "reading"}); !okAck(ack) || ack.ID != "reading" {
		t.Fatalf("placing it again keeps the id: %+v", ack)
	}
	if n := len(state(viaAgent.Agent.ID).Screens); n != 1+len(tp.Screens) {
		t.Fatalf("no copies: %d screens", n)
	}

	// an id taken by a screen from elsewhere gets a copy id, as the app's copyId names it
	if ack := send(map[string]any{"type": "ui.put", "screen": json.RawMessage(`{"version":1,"id":"today","title":"Mine","icon":"star","template":"custom","blocks":[{"type":"divider"}]}`), "place": "off"}); !okAck(ack) {
		t.Fatalf("own today: %+v", ack)
	}
	if ack := send(map[string]any{"type": "ui.template", "id": "today", "place": "off"}); !okAck(ack) || ack.ID != "today-2" {
		t.Fatalf("copy id: %+v", ack)
	}
	var head struct {
		Title    string `json:"title"`
		Template string `json:"template"`
	}
	now := state(viaAgent.Agent.ID)
	for _, s := range now.Screens {
		if s.ID == "today" {
			json.Unmarshal(s.Spec, &head)
			if head.Title != "Mine" {
				t.Fatalf("the screen from elsewhere is left alone: %s", s.Spec)
			}
		}
		if s.ID == "today-2" {
			json.Unmarshal(s.Spec, &head)
			if head.Template != "today" {
				t.Fatalf("the copy carries its template: %s", s.Spec)
			}
		}
	}
	if slices.Contains(now.Tabs, "today-2") {
		t.Fatalf("place off keeps it off the tabs: %v", now.Tabs)
	}

	if ack := send(map[string]any{"type": "ui.template", "id": "nope"}); ack.OK == nil || *ack.OK || !strings.Contains(ack.Reason, "computer") {
		t.Fatalf("an unknown template is refused and the reason lists the ids: %+v", ack)
	}

	// a sensor template fills only where sensors run: here the agent must announce them
	before := len(state(viaAgent.Agent.ID).Screens)
	if ack := send(map[string]any{"type": "ui.template", "id": "computer"}); ack.OK == nil || *ack.OK || !strings.Contains(ack.Reason, "센서") {
		t.Fatalf("computer without sensors is refused: %+v", ack)
	}
	if n := len(state(viaAgent.Agent.ID).Screens); n != before {
		t.Fatalf("a refused template saves nothing: %d → %d", before, n)
	}
	agent.Send(ctx, map[string]any{"type": "hello", "features": []string{"sensor.network", "sensor.disk", "sensor.system", "data.refresh"}})
	if ack := send(map[string]any{"type": "ui.template", "id": "computer"}); !okAck(ack) || ack.ID != "computer" {
		t.Fatalf("computer with the agent's sensors: %+v", ack)
	}
}

func TestAgentPutWarnsAboutNumbersThatNeverChange(t *testing.T) {
	h := decktest.New(t)
	a := h.CreateAgent("Agent A")
	c := h.ConnectClient()
	agent := h.StartFakeAgent(a.Token)
	h.WaitFor(c, "idle", decktest.AgentState(a.Agent.ID, "idle"))
	ctx, cancel := context.WithTimeout(context.Background(), testlimit.Wait)
	defer cancel()
	send := func(m map[string]any) protocol.ServerMessage {
		t.Helper()
		agent.Send(ctx, m)
		return recv(t, agent.Acks)
	}
	fixed := `{"version":1,"id":"ver","title":"Version","icon":"star","blocks":[{"type":"keyvalue","items":[{"label":"Installed","value":"0.21.3"}]},{"type":"button","label":"새로고침","say":"다시 확인해 줘"}]}`
	ack := send(map[string]any{"type": "ui.put", "screen": json.RawMessage(fixed)})
	if !okAck(ack) || !strings.Contains(ack.Reason, "keyvalue.items") || !strings.Contains(ack.Reason, "type refresh") {
		t.Fatalf("an accepted put warns about fixed values and a chat refresh button: %+v", ack)
	}
	stale := `{"version":1,"id":"prs","title":"PRs","icon":"star","blocks":[{"type":"list","items":{"$data":"prs.open"}}]}`
	if ack := send(map[string]any{"type": "ui.put", "screen": json.RawMessage(stale)}); !okAck(ack) || !strings.Contains(ack.Reason, "묶음 prs") {
		t.Fatalf("a bundle with no refresh is warned about: %+v", ack)
	}
	live := `{"version":1,"id":"prs","title":"PRs","icon":"star","blocks":[{"type":"refresh","say":"Recount","data":"prs","style":"icon"},{"type":"list","items":{"$data":"prs.open"}}]}`
	if ack := send(map[string]any{"type": "ui.put", "screen": json.RawMessage(live)}); !okAck(ack) || ack.Reason != "" {
		t.Fatalf("a bundle with a refresh is quiet: %+v", ack)
	}
	var res struct {
		Note string `json:"note"`
	}
	if s := h.API("POST", "/api/agents/"+a.Agent.ID+"/ui/screens?place=off", json.RawMessage(strings.Replace(fixed, `"ver"`, `"ver2"`, 1)), &res); s != http.StatusOK || res.Note != "" {
		t.Fatalf("the app's own saves get no agent warnings: %d %+v", s, res)
	}
}
