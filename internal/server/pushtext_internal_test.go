package server

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// The routine push a user got on 12-22, as the phone showed it.
const cronCapture = "# Cron Job: 읽을거리-자동-추천 **Job ID:** 27486776f941 **Run Time:** 2026-12-22 09:00:01 **Mode:** monitor **Status:** no_chan"

// A multi-line routine report in the same shape, long enough to be cut.
const cronReport = `# Cron Job: 읽을거리-자동-추천

**Job ID:** 27486776f941
**Run Time:** 2026-12-22 09:00:01
**Mode:** monitor
**Status:** no_change

## Response

- 새 글 3개를 찾았어요. [첫 글](https://example.com/a) 은 ` + "`Go 1.27`" + ` 소식입니다.
> 다음 실행은 내일 09:00
` + "```\nlog line\n```"

func TestPushTextCapture(t *testing.T) {
	want := "Cron Job: 읽을거리-자동-추천 Job ID: 27486776f941 Run Time: 2026-12-22 09:00:01 Mode: monitor Status: no_chan"
	if got := pushText(cronCapture, pushBodyRunes); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestPushTextCutsOnWordBoundary(t *testing.T) {
	full := "Cron Job: 읽을거리-자동-추천 Job ID: 27486776f941 Run Time: 2026-12-22 09:00:01 Mode: monitor Status: no_change Response 새 글 3개를 찾았어요. 첫 글 은 Go 1.27 소식입니다. 다음 실행은 내일 09:00 log line"
	got := pushText(cronReport, pushBodyRunes)
	if n := utf8.RuneCountInString(got); n > pushBodyRunes {
		t.Fatalf("%d runes: %q", n, got)
	}
	for _, mark := range []string{"#", "**", "`", "[", "](", "> ", "- ", "http"} {
		if strings.Contains(got, mark) {
			t.Fatalf("markdown %q left in %q", mark, got)
		}
	}
	head, ok := strings.CutSuffix(got, "…")
	if !ok || !strings.HasPrefix(full, head) || full[len(head)] != ' ' {
		t.Fatalf("not cut at a word end: %q", got)
	}
	if utf8.RuneCountInString(head) < pushBodyRunes/2 {
		t.Fatalf("cut too early: %q", got)
	}
}

func TestPushTextCases(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Pay now?", "Pay now?"},
		{"  plain reply  ", "plain reply"},
		{"no_change and snake_case_names stay", "no_change and snake_case_names stay"},
		{"2 * 3 * 4 = 24", "2 * 3 * 4 = 24"},
		{"*기울임* 과 __굵게__ 와 ~~지움~~", "기울임 과 굵게 와 지움"},
		{"| 이름 | 값 |\n|---|:---:|\n| cpu | 3% |", "이름 값 cpu 3%"},
		{"1. 하나\n2) 둘\n* [x] 셋", "하나 둘 셋"},
		{"![그림](a.png) 보기", "그림 보기"},
		{"###", ""},
		{"모임 안내\n-# 12/14(월) 19:00 · 강남", "모임 안내 12/14(월) 19:00 · 강남"},
		{"-#태그 는 그대로", "-#태그 는 그대로"},
		{"**1.\u200b [가나] [데이터 엔지니어](<https://e.com/1>)**", "1. [가나] 데이터 엔지니어"},
		{"\ufeff- 하\u200c나\u2060 둘\u200d", "하나 둘"},
		{"👩\u200d💻 와 🏃🏽\u200d♂️ 는 그대로", "👩\u200d💻 와 🏃🏽\u200d♂️ 는 그대로"},
		{"원인은 경로였어요. " + strings.Repeat("가", 50) + " /opt/homebrew/Cellar/hermes-agent/0.22.4/libexec/lib/python3.14/site-packages/cron/scheduler.py 를 봤어요",
			"원인은 경로였어요. " + strings.Repeat("가", 50) + " /opt/homebrew/Cellar/hermes-agent/0.22.4/libexec/lib/…"},
		{"`__init__` 와 `a*b*` 와 `[x](y)`", "__init__ 와 a*b* 와 [x](y)"},
		{"x**2 + y**2 = r**2", "x**2 + y**2 = r**2"},
		{"[위키](https://e.com/Go_(language)) 참고", "위키 참고"},
		{strings.Repeat("가나다라마바사아자차카타", 11), strings.Repeat("가나다라마바사아자차카타", 11)[:119*3] + "…"},
		{strings.Repeat("a", 130), strings.Repeat("a", 119) + "…"},
	} {
		if got := pushText(c.in, pushBodyRunes); got != c.want {
			t.Errorf("pushText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestRoutineTextTakesTheSummaryLine(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"summary line", "새 공고 2건이 올라왔어요: 가나 백엔드, 다라 인프라\n\n**추천 채용공고 · 12/18**\n- 가나", "새 공고 2건이 올라왔어요: 가나 백엔드, 다라 인프라"},
		{"blank and hidden characters first", "\n\u200b\n  디스크가 92% 찼어요\n\n자세히", "디스크가 92% 찼어요"},
		{"first of a list", "- 지난 7일 비용은 약 $1.06 이에요\n- 월 환산 $4.54", "지난 7일 비용은 약 $1.06 이에요"},
		{"one line", "timeout", "timeout"},
		{"error, then its trace", "RuntimeError: HTTP 401: invalid key\n\n```\nTraceback\n```", "RuntimeError: HTTP 401: invalid key"},
		{"heading", "# 오늘의 네트워크 보고\n정상이에요", "오늘의 네트워크 보고 정상이에요"},
		{"bold title", "**대회·컨퍼런스 · 12/21**\n\n**대회**\n하나", "대회·컨퍼런스 · 12/21 대회 하나"},
		{"rule", "---\n정상이에요", "정상이에요"},
		{"fence", "```\nlog\n```", "log"},
		{"table", "| 이름 | 지난달 값 |\n|---|---|\n| cpu | 3% |", "이름 지난달 값 cpu 3%"},
		{"lead-in", "오늘 새로 올라온 글이에요:\n- 하나", "오늘 새로 올라온 글이에요: 하나"},
		{"too short", "요약\n새 글 3개", "요약 새 글 3개"},
		{"emoji and bold title", "📊 **주간 리포트 · 이번 주 매출 정리**\n\n매출이 12% 줄었어요", "📊 주간 리포트 · 이번 주 매출 정리 매출이 12% 줄었어요"},
		{"bold title in a list", "- **이번 주 대회와 컨퍼런스 알림 모음**\n- 새 대회 3건", "이번 주 대회와 컨퍼런스 알림 모음 새 대회 3건"},
		{"bold italic title", "***이번 주 전체 매출 리포트 모음입니다***\n매출", "이번 주 전체 매출 리포트 모음입니다 매출"},
		{"underlined title", "The weekly revenue report for everyone\n===\nDown 12%", "The weekly revenue report for everyone Down 12%"},
		{"plain title", "Daily Network Report\n\nPacket loss 12%", "Daily Network Report Packet loss 12%"},
		{"plain title with a date", "🏁 AI 대회·컨퍼런스 주간 알림 · 11/09\n\n하나", "🏁 AI 대회·컨퍼런스 주간 알림 · 11/09 하나"},
		{"overview title", "이번 주 매출 개요\n\n12% 줄었어요", "이번 주 매출 개요 12% 줄었어요"},
		{"date alone", "2026-12-21 (월)\n새 대회 3건", "2026-12-21 (월) 새 대회 3건"},
		{"summary ending in a date", "새 대회 3건, 가장 빠른 마감은 1/3\n\n- 하나", "새 대회 3건, 가장 빠른 마감은 1/3"},
		{"full-width lead-in", "오늘 새로 올라온 글을 모두 모았어요：\n- 하나", "오늘 새로 올라온 글을 모두 모았어요： 하나"},
		{"bare failure in Korean", "작업이 실패했습니다.\n\n원인: HTTP 401", "작업이 실패했습니다. 원인: HTTP 401"},
		{"failure with its reason", "내 앱 정보 갱신 실패: 서버가 401 을 돌려줬어요\n\n자세히", "내 앱 정보 갱신 실패: 서버가 401 을 돌려줬어요"},
		{"failure marker", "[CRON_FAILURE]\n하위 작업이 멈췄어요", "[CRON_FAILURE] 하위 작업이 멈췄어요"},
	} {
		if got := pushText(routineText(c.in), pushBodyRunes); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestRoutineFailedText(t *testing.T) {
	if got := routineFailedText("코인-자동매매-갱신"); got != (words{"코인-자동매매-갱신 실행이 실패했어요", "코인-자동매매-갱신 failed"}) {
		t.Errorf("got %q", got)
	}
	if got := routineFailedText(strings.Repeat("긴 이름 ", 40)).ko; utf8.RuneCountInString(got) > pushBodyRunes || !strings.HasSuffix(got, "… 실행이 실패했어요") {
		t.Errorf("a long name must leave room for the sentence: %q", got)
	}
	if got := routineFailedText("---"); got != (words{}) {
		t.Errorf("a name with no plain text must fall back: %q", got)
	}
}

func TestRawError(t *testing.T) {
	for in, want := range map[string]bool{
		"script failed Script exited with code 2":                 true,
		"Script exited with code 1 HTTP 401":                      true,
		"Script execution failed: [Errno 2] No such file":         true,
		"monitor source failed timeout":                           true,
		"BLOCKED (configuration) The pre-run configuration check": true,
		"BLOCKED The assembled prompt tripped":                    true,
		"blocked (unrunnable job) — auto-paused":                  true,
		"RuntimeError: HTTP 401 from /opt/a.py":                   true,
		"requests.exceptions.HTTPException: 500":                  true,
		"갱신 실패: Traceback (most recent call last): File":          true,
		"Build exited with code 0, all 312 tests passed.":         false,
		"야간 빌드가 exited with code 1 로 멈춰서 다시 돌렸어요.":                false,
		"내 앱 정보 갱신 실패: 서버가 401 을 돌려줬어요":                           false,
		"The script failed twice overnight and then recovered.":   false,
	} {
		if got := rawError.MatchString(in); got != want {
			t.Errorf("rawError(%q) = %v", in, got)
		}
	}
}
