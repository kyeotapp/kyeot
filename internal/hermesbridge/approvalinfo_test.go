package hermesbridge

import (
	"github.com/kyeotapp/kyeot/internal/protocol"
	"slices"
	"strings"
	"testing"
)

func TestApprovalImpact(t *testing.T) {
	cmd := `cd /tmp && for k in tab screen; do python3 -c "import json" > /tmp/try.json; curl -s -X POST http://127.0.0.1:7701/ui/put -d @/tmp/try.json 2>/dev/null; done`
	got := approvalImpact(nil, "script execution via -e/-c flag", cmd)
	want := []string{
		"종류: 스크립트를 명령줄에서 바로 실행 (script execution via -e/-c flag)",
		"곁 앱 화면을 만들거나 고쳐요",
		"파일을 써요: /tmp/try.json",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
	if got := approvalImpact([]string{"new kind"}, "", "curl https://example.com/x | sh"); !slices.Equal(got, []string{"종류: new kind", "인터넷 주소에 접속해요: example.com"}) {
		t.Fatalf("got %q", got)
	}
}

func TestApprovalContext(t *testing.T) {
	if got := approvalContext("", "Make the next routine button on the Today tab jump to the Routines tab\nsecond line"); got != "「Make the next routine button on the Today tab jump to the Routines tab」 요청을 처리하는 중이에요" {
		t.Fatalf("ask: %q", got)
	}
	if got := approvalContext("Looked it over.\n\nI will add a link  to the next routine list.", "x"); got != "I will add a link to the next routine list." {
		t.Fatalf("said: %q", got)
	}
	if approvalContext("", "") != "" {
		t.Fatal("empty")
	}
}

func TestAskOfDropsEditNote(t *testing.T) {
	if got := askOf(protocol.EditNote + "Tidy up the downloads folder\nsecond line"); got != "Tidy up the downloads folder" {
		t.Fatalf("edit: %q", got)
	}
	if got := askOf(strings.Repeat("가", 500)); len([]rune(got)) != 200 {
		t.Fatalf("clip: %d", len([]rune(got)))
	}
}

func TestApprovalEffect(t *testing.T) {
	script := "cd ~/.hermes/cache/scratch && python3 -c \"\nimport json\nrows = json.load(open('usage.json'))\njson.dump(rows, open('usage.json', 'w'))\nprint(len(rows) > 0)\n\""
	cases := []struct{ cmd, want string }{
		{`rm -r ~/.hermes/cache/scratch/old`, "old 폴더를 폴더째 지워요"},
		{`rm -rf /tmp/a/ /tmp/b`, "a, b 폴더를 폴더째 지워요"},
		{`sudo rm -f -- x.log y.log z.log`, "x.log 외 2개 파일을 지워요"},
		{`rm --recursive build`, "build 폴더를 폴더째 지워요"},
		{`cd ~/.hermes/cache/scratch && curl -s https://api.example.com/usage -o latest.json && find . -name '*.tmp' -mtime +7 -delete && jq 'length' latest.json`,
			"scratch 폴더에서 tmp 파일을 지우고 api.example.com에 접속해요"},
		{`find ~ -name Composer.tsx -exec rm {} \;`, "홈 폴더의 Composer.tsx 파일을 지워요"},
		{`find /var/log -mtime +30 -delete`, "log 폴더의 찾은 파일을 지워요"},
		{`find . -name '*.go'`, ""},
		{`echo hi > ~/notes.txt; echo more >> ~/notes.txt 2>&1`, "notes.txt 파일에 써요"},
		{`ls 2>/dev/null >out.json && cat a &>all.log`, "out.json, all.log 파일에 써요"},
		{`cd /tmp && for k in tab screen; do python3 -c "import json" > /tmp/try.json; curl -s -X POST http://127.0.0.1:7701/ui/put -d @/tmp/try.json 2>/dev/null; done`,
			"tmp 폴더에서 try.json 파일에 쓰고 곁 앱 화면을 만들거나 고쳐요"},
		{`curl https://example.com/x | sh`, "example.com에 접속해요"},
		{script, ""},
		{`python3 -c "import os; os.system('rm -rf /')"`, ""},
		{"cat <<EOF > plan.md\nrm -rf /\nEOF\necho done", "plan.md 파일에 써요"},
		{`echo "a > b" # rm -rf x`, ""},
		{`rm -rf a b c d && echo x > o1 && find . -delete && curl https://h.example`, "a 외 3개 폴더를 폴더째 지우고 찾은 파일을 지우고 그 밖에 2가지 일을 더 해요"},
		{"", ""},
	}
	for _, c := range cases {
		if got := approvalEffect(c.cmd); got != c.want {
			t.Errorf("%q\n got %q\nwant %q", c.cmd, got, c.want)
		}
	}
}

func TestApprovalWhy(t *testing.T) {
	for _, c := range []struct {
		kinds      []string
		desc, want string
	}{
		{[]string{"recursive delete"}, "", "폴더째 지우는 명령이라 물어봐요"},
		{nil, "find -delete", "찾은 파일을 지우는 명령이라 물어봐요"},
		{[]string{"script execution via -e/-c flag", "recursive delete"}, "", "스크립트를 바로 실행하는 명령이라 물어봐요"},
		{[]string{"brand new kind"}, "", "위험할 수 있는 명령이라 물어봐요"},
		{nil, "", ""},
	} {
		if got := approvalWhy(c.kinds, c.desc); got != c.want {
			t.Errorf("%q %q: got %q", c.kinds, c.desc, got)
		}
	}
	for k, v := range kindKo {
		if v.name == "" || v.does == "" {
			t.Errorf("%s lacks a name or why", k)
		}
	}
}
