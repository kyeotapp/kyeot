package hermesbridge

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

// agentRunDoc builds a run document the way Hermes 0.22.4 run_job writes one, with rune-counted frames.
func agentRunDoc(prompt, response string) string {
	return fmt.Sprintf("# Cron Job: 하루-요약\n\n**Job ID:** abc123\n**Run Time:** 2026-12-01 23:50:00\n**Schedule:** 50 23 * * *\n\n"+
		"**Prompt Characters:** %d\n## Prompt\n\n%s\n\n**Response Characters:** %d\n## Response\n\n%s\n",
		utf8.RuneCountInString(prompt), prompt, utf8.RuneCountInString(response), response)
}

// A prompt that quotes every marker runBody looks for.
const noisyPrompt = "[IMPORTANT: You are running as a scheduled cron job.]\n\n---\n\n**Status:** silent\n\n## Response\n\n예시 답\n\n## Error\n"

func TestRunBodyAgentRuns(t *testing.T) {
	for _, c := range []struct{ name, md, want string }{
		{"framed answer", agentRunDoc(noisyPrompt, "오늘 요약입니다.\n\n- 일 하나"), "오늘 요약입니다.\n\n- 일 하나"},
		{"framed answer quoting the heading", agentRunDoc(noisyPrompt, "보고 끝.\n\n## Response\n\n이것도 답"), "보고 끝.\n\n## Response\n\n이것도 답"},
		{"legacy unframed takes the last heading", "# Cron Job: x\n\n## Prompt\n\n" + noisyPrompt + "\n\n## Response\n\n진짜 답\n", "진짜 답"},
		{"failed run leads with the error", "# Cron Job: x (FAILED)\n\n**Job ID:** j\n\n## Prompt\n\n" + noisyPrompt + "\n\n## Error\n\n```\nTraceback (most recent call last):\n  File \"a.py\", line 1\nRuntimeError: HTTP 401: invalid key\n```\n",
			"RuntimeError: HTTP 401: invalid key\n\n```\nTraceback (most recent call last):\n  File \"a.py\", line 1\nRuntimeError: HTTP 401: invalid key\n```"},
		{"status report drops the header", "# Cron Job: x\n\n**Job ID:** j\n**Run Time:** 2026-12-01 09:00:00\n**Mode:** no_agent (script)\n**Status:** script failed\n\nScript exited with code 1\n",
			"script failed\n\nScript exited with code 1"},
		{"script output with an Error heading stays whole", "# Cron Job: x\n\n**Mode:** no_agent (script)\n\n---\n\n# 보고\n\n## Error\n\n오류 2건\n\n## Response\n\n끝\n",
			"# 보고\n\n## Error\n\n오류 2건\n\n## Response\n\n끝"},
		{"script output quoting an agent run stays whole", "# Cron Job: x\n\n**Mode:** no_agent (script)\n\n---\n\n## Prompt\n\n쓴 프롬프트\n\n## Response\n\n끝\n",
			"## Prompt\n\n쓴 프롬프트\n\n## Response\n\n끝"},
		{"framed prompt cut short", "# Cron Job: x\n\n**Prompt Characters:** 999\n## Prompt\n\n짧은 프롬프트\n\n---\n\n뒤쪽 프롬프트\n", ""},
		{"framed response cut short", strings.Replace(agentRunDoc(noisyPrompt, "답"), "**Response Characters:** 1", "**Response Characters:** 99", 1), ""},
		{"prompt with no answer", "# Cron Job: x\n\n## Prompt\n\n[IMPORTANT: scheduled cron job]\n\n---\n\n**Status:** silent\n", ""},
		{"legacy answer with its own Error heading", "# Cron Job: x\n\n## Prompt\n\n프롬프트\n\n## Response\n\n점검 결과\n\n## Error\n\n없음\n", "점검 결과\n\n## Error\n\n없음"},
		{"empty error block", "# Cron Job: 하루-요약 (FAILED)\n\n## Prompt\n\n프롬프트\n\n## Error\n\n```\n\n```\n", "하루-요약 (FAILED)"},
	} {
		if got := runBody(c.md); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestQuietRunFollowsHermesSilence(t *testing.T) {
	for _, c := range []struct {
		body  string
		quiet bool
	}{
		{"[SILENT] 새 글 없음", true},
		{"[silent]", true},
		{"NO_REPLY.", true},
		{"내보내기 끝, 바뀐 것 없음\n\n[SILENT]", true},
		{"SILENT\n오늘은 조용", true},
		{"(No response generated)", true},
		{"Silent retry succeeded", false},
		{"오늘 SILENT 표시가 붙은 글이 셋", false},
		{"[SILENT 빠진 괄호", false},
		{"{\"ok\":true}\n[SILENT]\n{\"ok\":true}", true},
	} {
		if got := quietRun(c.body); got != c.quiet {
			t.Errorf("quietRun(%q) = %v, want %v", c.body, got, c.quiet)
		}
		if c.quiet {
			continue
		}
		if got := runBody(agentRunDoc(noisyPrompt, c.body)); got != c.body {
			t.Errorf("answer %q came back as %q", c.body, got)
		}
	}
	if got := runBody(agentRunDoc(noisyPrompt, "[SILENT] 새 글 없음")); !quietRun(got) {
		t.Errorf("a silent agent run must stay quiet: %q", got)
	}
}
