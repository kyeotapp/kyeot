package protocol

import (
	"strings"
	"testing"
)

func TestValidSchedule(t *testing.T) {
	for s, want := range map[string]bool{
		"0 9 * * *": true, "30 18 * * 1-5": true, "0 9 * * 1,4": true, "*/15 * * * *": true,
		"every 2h": true, "30m": true, "every 0h": false, "0 9 * *": false,
		"0 9 * * *; rm -rf /": false, "--help": false, "": false, "0 9 * * * *": false,
	} {
		if got := ValidSchedule(s); got != want {
			t.Errorf("%q: got %v want %v", s, got, want)
		}
	}
}

func TestParseUIVersionsAndRevert(t *testing.T) {
	for raw, want := range map[string]bool{
		`{"type":"ui.versions","id":"habits"}`:        true,
		`{"type":"ui.versions"}`:                      false,
		`{"type":"ui.revert","id":"habits","to":3}`:   true,
		`{"type":"ui.revert","id":"habits"}`:          false,
		`{"type":"ui.revert","id":"habits","to":0}`:   false,
		`{"type":"ui.revert","id":"habits","to":-2}`:  false,
		`{"type":"ui.revert","id":"habits","to":"3"}`: false,
		`{"type":"ui.revert","to":3}`:                 false,
	} {
		msg, _, ok := ParseAgentMessage([]byte(raw))
		if ok != want {
			t.Errorf("%s: ok=%v, want %v", raw, ok, want)
		}
		if ok && msg.Type == "ui.revert" && msg.To != 3 {
			t.Errorf("%s: to=%d", raw, msg.To)
		}
	}
}

func TestCheckAgentMessageNamesTheField(t *testing.T) {
	for raw, want := range map[string]string{
		`[]`:              "not a JSON object",
		`{"text":"hi"}`:   `"type" is missing`,
		`{"type":"nope"}`: `unknown type "nope"`,
		`{"type":"approval","task":"t1","id":"a1","title":"ok?","options":["yes"]}`: `approval needs "question"`,
		`{"type":"approval","task":"t1","id":"a1","question":"ok?"}`:                `approval needs "options"`,
		`{"type":"task.end","task":"t1","state":"done"}`:                            `task.end needs "result"`,
		`{"type":"task.end","task":"t1","result":"ok"}`:                             `"result" must be one of`,
		`{"type":"task.open","task":"t1","title":42}`:                               `"title" must be string`,
		`{"type":"ui.layout"}`:                                                      `ui.layout needs "tabs"`,
		`{"type":"data.put","name":"x","data":[1]}`:                                 `data.put needs "data" as an object`,
		`{"type":"message","task":"t1","text":"hi","scopes":[1]}`:                   `"scopes" must be object, not array`,
		`{"type":"approval","task":"t1","id":"a1","question":"q","options":{}}`:     `"options" must be array, not object`,
		`{"type":"ui.put","name":"s","screen":{},"place":"bar"}`:                    `"place" must be one of tab, off, hidden`,
		`{"type":"ui.template","id":"computer","place":"bar"}`:                      `ui.template "place" must be one of tab, off, hidden`,
		`{"type":"ui.template"}`:                                                    `"id"`,
	} {
		_, _, problem := CheckAgentMessage([]byte(raw))
		if !strings.Contains(problem, want) {
			t.Errorf("%s: problem %q, want it to contain %q", raw, problem, want)
		}
	}
	long := strings.Repeat("x", 500)
	if _, _, problem := CheckAgentMessage([]byte(`{"type":"` + long + `"}`)); strings.Contains(problem, strings.Repeat("x", 65)) || !strings.Contains(problem, strings.Repeat("x", 64)+"…") {
		t.Errorf("long type not clipped: %q", problem)
	}
	if _, _, problem := CheckAgentMessage([]byte(`{"type":"task.end","task":"t1","result":"` + long + `"}`)); strings.Contains(problem, strings.Repeat("x", 65)) {
		t.Errorf("long enum value not clipped: %q", problem)
	}
	if _, _, problem := CheckAgentMessage([]byte(`{"type":"message","task":"t1","text":"hi"}`)); problem != "" {
		t.Errorf("valid message: problem %q", problem)
	}
}
