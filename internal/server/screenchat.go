package server

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/kyeotapp/kyeot/internal/protocol"
	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

// ScreenChat is the hidden conversation tied to one agent screen: the app opens it over the tab to change that screen.
type ScreenChat struct {
	Screen string        `json:"screen"`
	Task   protocol.Task `json:"task"`
}

// ScreenChats lists the agent's screen conversations.
func (h *hub) ScreenChats(ownerID, agentID string) ([]ScreenChat, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.store.AgentOwnedBy(agentID, ownerID) {
		return nil, reject(http.StatusNotFound, "agent not found")
	}
	rows, err := h.store.ScreenTasks(ownerID, agentID)
	if err != nil {
		return nil, err
	}
	out := []ScreenChat{}
	for _, r := range rows {
		t, err := h.store.Task(r.TaskID)
		if err != nil {
			return nil, err
		}
		out = append(out, ScreenChat{Screen: r.ScreenID, Task: t.Task})
	}
	return out, nil
}

// SendScreenChat sends text in the screen's conversation. The first send starts it, hidden and tied to the screen,
// with a note telling the agent which screen to change. Later sends continue the same task (same agent session).
// about is the screen's own request from the entry the person pressed (a button's say); it goes to the agent with this text.
// The note and about go only to the agent, in its text, so any agent reads them; the conversation keeps the person's words.
// With draft (ui.chatDraft) what the agent changes for the screen waits in a draft until the person saves it.
func (h *hub) SendScreenChat(ownerID, agentID, screenID, text, about, lang string, block *ChatBlock, draft bool) (protocol.Task, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.store.AgentOwnedBy(agentID, ownerID) {
		return protocol.Task{}, reject(http.StatusNotFound, "agent not found")
	}
	if text == "" {
		return protocol.Task{}, reject(http.StatusBadRequest, "text is required")
	}
	screens, err := h.store.Screens(agentID)
	if err != nil {
		return protocol.Task{}, err
	}
	var title string
	var stored []byte
	found := false
	for _, s := range screens {
		if s.ID == screenID {
			found = true
			stored = s.Spec
			var spec struct {
				Title string `json:"title"`
			}
			json.Unmarshal(s.Spec, &spec)
			title = spec.Title
		}
	}
	if !found {
		return protocol.Task{}, reject(http.StatusNotFound, "없는 화면 "+screenID)
	}
	if len([]rune(about)) > maxScreenChatAbout {
		return protocol.Task{}, reject(http.StatusBadRequest, fmt.Sprintf("about: %d characters max", maxScreenChatAbout))
	}
	if err := block.check(); err != nil {
		return protocol.Task{}, err
	}
	if block != nil {
		if d, ok, _ := h.store.DraftOf(agentID, screenID); draft && ok && d.Spec != nil {
			stored = d.Spec // the tab shows the edit so far, and so does the agent's list
		}
		if parts, err := h.parts(agentID); err == nil {
			var typ string
			block.Index, typ, block.part = uicatalog.AgentBlock(stored, parts, block.Index, block.Expanded, block.Label)
			block.Type = cmp.Or(typ, block.Type)
		}
	}
	if draft {
		if err := h.store.StartDraft(ownerID, agentID, screenID); err != nil {
			return protocol.Task{}, err
		}
	} else if err := h.store.SkipDraft(agentID, screenID); err != nil {
		return protocol.Task{}, err
	}
	if id := h.store.ScreenTaskOf(ownerID, agentID, screenID); id != "" {
		if err := h.sendMessage(ownerID, id, text, screenChatText("", about, block.line(lang), text, lang), 0, 0, nil, ""); err != nil {
			return protocol.Task{}, err
		}
		delete(h.fences, agentID) // the person is talking to this agent again: its writes are wanted, on any screen
		t, err := h.store.Task(id)
		return t.Task, err
	}
	agentText := screenChatText(screenChatNote(title, screenID, lang, draft), about, block.line(lang), text, lang)
	t, err := h.startTaskLocked(ownerID, agentID, text, lang, nil, startOpts{hidden: true, screen: screenID, agentText: agentText})
	if err == nil {
		delete(h.fences, agentID)
	}
	return t, err
}

const maxScreenChatAbout = 4000

// ChatBlock is the block the person picked on the screen before speaking (ui.chatBlock): its place among the blocks the app draws, its type and its shown name.
type ChatBlock struct {
	Index int    `json:"index"`
	Type  string `json:"type"`
	Label string `json:"label"`
	// Expanded: Index counts the blocks of an old costs block too (costs.blocks). Older apps draw it whole and send its part in Label.
	Expanded bool   `json:"expanded"`
	part     string // the use's part id when the block comes from an assembly part
}

func (b *ChatBlock) check() error {
	if b == nil {
		return nil
	}
	b.Label = strings.Join(strings.Fields(b.Label), " ") // one line for the agent
	if b.Index < 0 || b.Index > 999 || len([]rune(b.Type)) > 40 || len([]rune(b.Label)) > 200 {
		return reject(http.StatusBadRequest, "block: index 0-999, type 40 and label 200 characters max")
	}
	return nil
}

// line tells the agent which block the person means. Empty without a block.
func (b *ChatBlock) line(lang string) string {
	if b == nil {
		return ""
	}
	if lang == "en" {
		s := fmt.Sprintf("The person picked one block before speaking: blocks[%d] of the screen you saved, type %s", b.Index, b.Type)
		if b.Label != "" {
			s += fmt.Sprintf(", shown as %q", b.Label)
		}
		if b.part != "" {
			s += fmt.Sprintf(", drawn by your part %q (blocks[%d] is its use; change the part to change the block)", b.part, b.Index)
		}
		return s + ". \"This\" in their words means that block."
	}
	s := fmt.Sprintf("사용자가 말하기 전에 칸 하나를 골랐어요: 저장한 화면의 blocks[%d], 부품 %s", b.Index, b.Type)
	if b.Label != "" {
		s += fmt.Sprintf(", 보이는 이름 「%s」", b.Label)
	}
	if b.part != "" {
		s += fmt.Sprintf(", 조립 부품 %s 가 그리는 칸(blocks[%d] 는 그 use, 칸을 바꾸려면 부품을 고친다)", b.part, b.Index)
	}
	return s + ". 사용자의 말에서 「이 칸」은 그 칸이에요."
}

// screenChatText is what the agent reads: the note, the screen's request, the picked block, then the person's words. Just text when all are empty.
func screenChatText(note, about, block, text, lang string) string {
	if note == "" && about == "" && block == "" {
		return ""
	}
	head := []string{}
	if note != "" {
		head = append(head, note)
	}
	if about != "" {
		if lang == "en" {
			head = append(head, "Request from the screen: "+about)
		} else {
			head = append(head, "화면의 부탁: "+about)
		}
	}
	if block != "" {
		head = append(head, block)
	}
	said := "사용자의 말:"
	if lang == "en" {
		said = "The person says:"
	}
	return strings.Join(head, "\n\n") + "\n\n" + said + "\n" + text
}

// screenChatNote tells the agent the conversation is about one screen. The agent contract does not change: it may just answer.
// screenChatNote opens a screen's conversation for the agent. In a draft edit the screen cannot be removed, so the note does not offer it.
func screenChatNote(title, id, lang string, draft bool) string {
	if lang == "en" {
		remove := "; removing it ends this conversation"
		if draft {
			remove = ""
		}
		return fmt.Sprintf("This conversation is about the screen %q (id %s) in the person's app. They want to change that screen: update the same screen (put it again with id %s%s) as they ask, then say briefly what changed.", title, id, id, remove)
	}
	remove := "(화면을 지우면 이 대화도 끝나요)"
	if draft {
		remove = ""
	}
	return fmt.Sprintf("이 대화는 사용자 앱의 「%s」 화면(id %s)을 고치는 대화예요. 사용자가 말하는 대로 같은 화면을 id %s 그대로 다시 올려 고치고%s, 무엇을 바꿨는지 짧게 알려 주세요.", title, id, id, remove)
}

// dropScreenChat deletes the screen's conversation with the screen. An open one is cancelled at the agent first.
func (h *hub) dropScreenChat(ownerID, agentID, screenID string) error {
	id := h.store.ScreenTaskOf(ownerID, agentID, screenID)
	if id == "" {
		return nil
	}
	if t, err := h.store.Task(id); err == nil && !protocol.TaskFinished(t.State) {
		h.toAgent(agentID, protocol.ServerMessage{Type: "cancel", Task: id})
	}
	_, files, err := h.store.DeleteScreenTask(ownerID, agentID, screenID)
	if err == nil && h.dropFiles != nil {
		h.dropFiles("screen chat delete", files)
	}
	return err
}
