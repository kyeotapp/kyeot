package server

// words is a notification text the server writes, in each language the app has. Text an agent or a person wrote is the same in both.
type words struct{ ko, en string }

// in is Korean for a phone whose app does not say its language.
func (w words) in(lang string) string {
	if lang == "en" {
		return w.en
	}
	return w.ko
}

func asWritten(s string) words { return words{s, s} }

// The English matches the relay's fixed text (scripts/push-relay TEXT in the app repository).
var (
	answerFallback   = words{"답이 도착했어요", "A reply has arrived"}
	approvalFallback = words{"확인이 필요해요", "Your approval is needed"}
	taskFailedText   = words{"작업이 끝나지 못했어요", "A task could not finish"}
	routineFailed    = words{"루틴이 실패했어요", "A routine failed"}
	noEffect         = words{"하는 일 설명이 없어요", "No description of what it does"}
)

// routineFailedText is empty when nothing of the name is left as plain text.
func routineFailedText(name string) words {
	if name = pushText(name, routineNameRunes); name == "" {
		return words{}
	}
	return words{name + " 실행이 실패했어요", name + " failed"}
}

func reportTitle(room string) words {
	return words{room + "에 신고가 들어왔어요", "New report in " + room}
}

var reportReason = map[string]words{
	"spam":          {"스팸이나 광고", "Spam or ads"},
	"harassment":    {"괴롭힘이나 욕설", "Harassment or abuse"},
	"inappropriate": {"부적절한 내용", "Inappropriate content"},
	"other":         {"기타", "Other"},
}

var joinTitle = words{"곁", "kyeot"}

func joinText(name, inviter, room string) words {
	return words{name + " 님이 " + inviter + " 님의 방 「" + room + "」에 들어오려 해요", name + " wants to join " + inviter + "’s room “" + room + "”"}
}
