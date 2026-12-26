package deckui

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/kyeotapp/kyeot/internal/guide"
)

// Form is how one action is sent to the bridge's local address (internal/hermesbridge/uiapi.go).
type Form struct {
	Method, Path string   // Path may hold {id}, filled from the scalar PathArg
	PathArg      string   // scalar that goes into the path
	Query        []string // scalars sent in the query string
	Body         []Sent   // scalars sent in the JSON body
	Payload      string   // "": no payload; "*": the payload is the body; else the body field that holds it
}

// Sent is a scalar sent in the body under another name.
type Sent struct{ Scalar, As string }

// Forms maps every action to its route. A route added to uiapi.go without a line here fails TestEveryRouteHasAForm.
var Forms = map[string]Form{
	"ui.list":        {Method: "GET", Path: "/ui"},
	"ui.put":         {Method: "POST", Path: "/ui/put", Query: []string{"place", "replace"}, Payload: "*"},
	"ui.template":    {Method: "POST", Path: "/ui/template", Query: []string{"place", "replace", "lang"}, Body: []Sent{{"id", "id"}}},
	"ui.remove":      {Method: "POST", Path: "/ui/remove", Body: []Sent{{"id", "id"}}},
	"ui.layout":      {Method: "POST", Path: "/ui/layout", Payload: "tabs"},
	"ui.versions":    {Method: "GET", Path: "/ui/screens/{id}/versions", PathArg: "id"},
	"ui.view":        {Method: "GET", Path: "/ui/screens/{id}/view", PathArg: "id"},
	"ui.revert":      {Method: "POST", Path: "/ui/screens/{id}/revert", PathArg: "id", Body: []Sent{{"to", "version"}}},
	"ui.part.put":    {Method: "POST", Path: "/ui/part/put", Payload: "*"},
	"ui.part.remove": {Method: "POST", Path: "/ui/part/remove", Body: []Sent{{"id", "id"}}},
	"data.put":       {Method: "POST", Path: "/data/put", Body: []Sent{{"name", "name"}}, Payload: "data"},
	"data.remove":    {Method: "POST", Path: "/data/remove", Body: []Sent{{"name", "name"}}},
	"note.add":       {Method: "POST", Path: "/note/add", Body: []Sent{{"to", "to"}}, Payload: "text"},
	"note.find":      {Method: "GET", Path: "/note/find", Query: []string{"q", "ref"}},
}

// Bridge writes calls as curl commands for the bridge's local address. base is that bridge's own address, with its
// profile key when it has one (http://127.0.0.1:7701 or http://127.0.0.1:7701/h/<key>).
func Bridge(base string) guide.Dialect { return BridgeTagged(base, "") }

// BridgeTagged is Bridge with a tag put into every body file name. A bridge gives each page it serves a fresh tag, so
// the file one conversation saved is never in the way of the next: Hermes refuses to write over a file its session did
// not make. The body stays in a file and is not sent inline (a heredoc, a long -d): Hermes scans a command's whole
// text, body included, and asks the person to approve when the body's words look like a dangerous command (a note
// that says "rm -rf", "git push --force"); a task nobody sees hangs on that. Removing the file in the same command
// (rm under /tmp) asks for approval too.
func BridgeTagged(base, tag string) guide.Dialect {
	if !plainValue.MatchString(tag) {
		tag = ""
	}
	return bridge{strings.TrimRight(base, "/"), tag}
}

type bridge struct{ base, tag string }

func (b bridge) Header() string {
	return "A page written as → guide/<page> is read with `curl -s " + b.base + "/guide/<page>`; → guide/component/<name> and → guide/template/<id> are read the same way. " +
		"A call on a page is a command to run as written. The reply to a write is the ack `{ \"ok\", \"id\", \"reason\", \"guide\" }`; a rejection is HTTP 400 with `\"ok\": false`."
}

var (
	plainValue  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	shellUnsafe = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "`", "\\`")
)

// isPlaceholder reports a value written as <words> for the reader to fill in.
func isPlaceholder(v string) bool { return strings.HasPrefix(v, "<") && strings.HasSuffix(v, ">") }

func (b bridge) Call(c guide.Call) ([]string, error) {
	f, ok := Forms[c.Action.Name]
	if !ok {
		return nil, fmt.Errorf("the bridge has no route for %s", c.Action.Name)
	}
	path := f.Path
	if f.PathArg != "" {
		v := c.Arg(f.PathArg)
		if !isPlaceholder(v) {
			v = url.PathEscape(v)
		}
		path = strings.Replace(path, "{"+f.PathArg+"}", v, 1)
	}
	target := b.base + path
	if f.Method == "GET" {
		cmd, args := "curl -s ", ""
		for _, k := range f.Query { // every query value rides along, not only the last
			if v := c.Arg(k); v != "" {
				args += ` --data-urlencode "` + k + "=" + shellUnsafe.Replace(v) + `"`
			}
		}
		if args != "" {
			cmd += "-G "
		}
		return []string{"```bash", cmd + target + args, "```"}, nil
	}
	var query []string
	for _, k := range f.Query {
		if v := c.Arg(k); v != "" {
			if !isPlaceholder(v) {
				v = url.QueryEscape(v)
			}
			query = append(query, k+"="+v)
		}
	}
	if len(query) > 0 {
		target = `"` + target + "?" + strings.Join(query, "&") + `"`
	}
	var fields []guide.Field
	if f.Payload != "" && f.Payload != "*" && c.Action.Payload == guide.TextPayload {
		fields = append(fields, guide.Field{Name: f.Payload, Value: guide.PayloadValue(c)}) // the text first, then where it goes
	}
	for _, s := range f.Body {
		if v := c.Arg(s.Scalar); v != "" {
			sc, _ := scalarOf(c.Action, s.Scalar)
			fields = append(fields, guide.Field{Name: s.As, Value: guide.ScalarValue(sc, v)})
		}
	}
	if f.Payload != "" && f.Payload != "*" && c.Action.Payload != guide.TextPayload {
		fields = append(fields, guide.Field{Name: f.Payload, Value: guide.PayloadValue(c)})
	}
	post := "curl -s -X POST " + target + " -H 'Content-Type: application/json' "
	if f.Payload == "" {
		body := strings.Join(guide.Object(fields), "\n")
		if !strings.Contains(body, "'") {
			return []string{"```bash", post + "-d '" + body + "'", "```"}, nil
		}
	}
	// A body with a payload goes through a file: Hermes asks the user to approve inline scripts, and a long -d breaks on quotes.
	body := guide.Object(fields)
	if f.Payload == "*" {
		body = strings.Split(c.Payload, "\n")
	}
	file := bodyFile(c, b.tag)
	out := append([]string{"Save this body as `" + file + "`:", "```json"}, body...)
	return append(out, "```", "Then send it once, with one `terminal` command:", "```bash", post+"--data @"+file, "```"), nil
}

func scalarOf(a guide.Action, key string) (guide.Scalar, bool) {
	for _, s := range a.Scalars {
		if s.Key == key {
			return s, true
		}
	}
	return guide.Scalar{}, false
}

// bodyFile names the file a call's body is saved in: the action, what it writes when that is a plain name, then the tag.
func bodyFile(c guide.Call, tag string) string {
	name := strings.ReplaceAll(c.Action.Name, ".", "-")
	what := c.Arg("name")
	if what == "" {
		var head struct {
			ID string `json:"id"`
		}
		if json.Unmarshal([]byte(c.Payload), &head) == nil {
			what = head.ID
		}
	}
	if plainValue.MatchString(what) {
		name += "-" + what
	}
	if tag != "" {
		name += "-" + tag
	}
	return "/tmp/deck-" + name + ".json"
}
