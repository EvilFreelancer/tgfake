package server

import (
	"net/url"
	"strings"
	"testing"

	"github.com/EvilFreelancer/tgfake/pkg/botapi"
)

func chatInfoStand(t *testing.T) *stand {
	t.Helper()
	s := newStand(t, Options{BotID: 7001})
	err := s.fake.ConfigureChat(ChatConfiguration{
		Chat: botapi.ChatFullInfo{"id": int64(-100), "type": "supergroup", "title": "mods"},
		Members: []botapi.ChatMember{
			{"status": "administrator", "user": map[string]any{"id": int64(7001), "is_bot": true, "first_name": "tgfake"}, "can_change_info": true},
			{"status": "member", "user": map[string]any{"id": int64(42), "is_bot": false, "first_name": "Bob"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func chatResult(t *testing.T, s *stand, chatID string) map[string]any {
	t.Helper()
	code, body := s.call("getChat", url.Values{"chat_id": {chatID}})
	if code != 200 {
		t.Fatalf("getChat: %d %v", code, body)
	}
	return result(t, body)
}

func TestSetChatTitleUpdatesChatEverywhere(t *testing.T) {
	s := chatInfoStand(t)
	code, body := s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {"renamed"}})
	if code != 200 || body["result"] != true {
		t.Fatalf("setChatTitle: %d %v", code, body)
	}
	if got := chatResult(t, s, "-100")["title"]; got != "renamed" {
		t.Fatalf("getChat title = %v", got)
	}
	s.fake.mu.Lock()
	chat := s.fake.chats[-100]
	if chat.title != "renamed" || chat.info["title"] != "renamed" {
		t.Fatalf("state: title %q info %v", chat.title, chat.info["title"])
	}
	if len(s.fake.pending) != 1 || s.fake.pending[0].Message == nil {
		s.fake.mu.Unlock()
		t.Fatalf("pending updates: %#v", s.fake.pending)
	}
	msg := s.fake.pending[0].Message
	s.fake.mu.Unlock()
	if msg.NewChatTitle != "renamed" || msg.Chat.Title != "renamed" {
		t.Fatalf("service message: %#v", msg)
	}
	if msg.From == nil || !msg.From.IsBot || msg.From.ID != 7001 {
		t.Fatalf("service message sender: %#v", msg.From)
	}
	view := s.fake.Chat(-100)
	found := false
	for _, m := range view.Messages {
		if m.NewChatTitle == "renamed" {
			found = true
			if m.From != "bot" {
				t.Fatalf("service message not from the bot: %#v", m)
			}
		}
	}
	if !found {
		t.Fatalf("no title service message in the transcript:\n%s", view.Text())
	}
	if !strings.Contains(view.Text(), "[chat title changed: renamed]") {
		t.Fatalf("title service message is not rendered in the transcript:\n%s", view.Text())
	}
}

func TestSetChatDescriptionSetAndClear(t *testing.T) {
	s := chatInfoStand(t)
	code, body := s.call("setChatDescription", url.Values{"chat_id": {"-100"}, "description": {"about the group"}})
	if code != 200 || body["result"] != true {
		t.Fatalf("setChatDescription: %d %v", code, body)
	}
	if got := chatResult(t, s, "-100")["description"]; got != "about the group" {
		t.Fatalf("getChat description = %v", got)
	}
	// Telegram emits no service message for a description change.
	s.fake.mu.Lock()
	pending := len(s.fake.pending)
	s.fake.mu.Unlock()
	if pending != 0 {
		t.Fatalf("a description change must not emit a service message, pending: %d", pending)
	}
	// An empty description clears the field; getChat omits it.
	code, body = s.call("setChatDescription", url.Values{"chat_id": {"-100"}, "description": {""}})
	if code != 200 || body["result"] != true {
		t.Fatalf("clear: %d %v", code, body)
	}
	if _, present := chatResult(t, s, "-100")["description"]; present {
		t.Fatal("getChat still carries a cleared description")
	}
	// A missing description parameter clears too.
	s.call("setChatDescription", url.Values{"chat_id": {"-100"}, "description": {"again"}})
	code, body = s.call("setChatDescription", url.Values{"chat_id": {"-100"}})
	if code != 200 {
		t.Fatalf("missing description: %d %v", code, body)
	}
	if _, present := chatResult(t, s, "-100")["description"]; present {
		t.Fatal("missing description did not clear")
	}
}

func TestSetChatTitleAndDescriptionRefusals(t *testing.T) {
	s := chatInfoStand(t)
	long := strings.Repeat("x", 200)
	tooLong := strings.Repeat("x", 256)
	for _, tc := range []struct {
		name, method, title, description, want string
	}{
		{"title not modified", "setChatTitle", "mods", "", "Bad Request: chat title is not modified"},
		{"description not modified when empty", "setChatDescription", "", "", "Bad Request: chat description is not modified"},
		{"title too long", "setChatTitle", long, "", "Bad Request: chat title is too long"},
		{"description too long", "setChatDescription", "", tooLong, "Bad Request: chat description is too long"},
		{"empty title", "setChatTitle", "", "", "Bad Request: chat title is empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			form := url.Values{"chat_id": {"-100"}}
			if tc.title != "" || tc.method == "setChatTitle" {
				form.Set("title", tc.title)
			}
			if tc.description != "" {
				form.Set("description", tc.description)
			}
			code, body := s.call(tc.method, form)
			if code != 400 || body["description"] != tc.want {
				t.Fatalf("got %d %v, want %q", code, body, tc.want)
			}
		})
	}
}

func TestSetChatTitleAndDescriptionChatRefusals(t *testing.T) {
	s := chatInfoStand(t)
	for _, method := range []string{"setChatTitle", "setChatDescription"} {
		code, body := s.call(method, url.Values{"title": {"x"}, "description": {"x"}})
		if code != 400 || body["description"] != "Bad Request: chat_id is empty" {
			t.Fatalf("%s empty chat: %d %v", method, code, body)
		}
		code, body = s.call(method, url.Values{"chat_id": {"-999"}, "title": {"x"}, "description": {"x"}})
		if code != 400 || body["description"] != "Bad Request: chat not found" {
			t.Fatalf("%s unknown chat: %d %v", method, code, body)
		}
	}
	// Private chats carry no title or description.
	s.sim("POST", "/sim/message", map[string]any{"chat_id": 4242, "text": "hi"})
	for _, method := range []string{"setChatTitle", "setChatDescription"} {
		code, body := s.call(method, url.Values{"chat_id": {"4242"}, "title": {"x"}, "description": {"x"}})
		if code != 400 {
			t.Fatalf("%s on a private chat must be refused: %d %v", method, code, body)
		}
	}
}

func TestSetChatTitleAndDescriptionRights(t *testing.T) {
	s := chatInfoStand(t)
	// An administrator without can_change_info is refused with the per-method text.
	s.fake.mu.Lock()
	delete(s.fake.chats[-100].members[7001], "can_change_info")
	s.fake.mu.Unlock()
	code, body := s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {"new"}})
	if code != 400 || body["description"] != "Bad Request: not enough rights to change chat title" {
		t.Fatalf("title rights: %d %v", code, body)
	}
	code, body = s.call("setChatDescription", url.Values{"chat_id": {"-100"}, "description": {"new"}})
	if code != 400 || body["description"] != "Bad Request: not enough rights to change chat description" {
		t.Fatalf("description rights: %d %v", code, body)
	}
	// A plain member bot needs to be an administrator at all.
	s.fake.mu.Lock()
	s.fake.chats[-100].members[7001] = userMember(s.fake.botUser())
	s.fake.mu.Unlock()
	code, body = s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {"new"}})
	if code != 400 || body["description"] != "Bad Request: CHAT_ADMIN_REQUIRED" {
		t.Fatalf("member bot: %d %v", code, body)
	}
	// The creator passes without further rights.
	s.fake.mu.Lock()
	member := chatInfoStandCreator()
	s.fake.chats[-100].members[7001] = member
	s.fake.mu.Unlock()
	code, body = s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {"new"}})
	if code != 200 {
		t.Fatalf("creator: %d %v", code, body)
	}
}

func chatInfoStandCreator() map[string]any {
	return map[string]any{"status": "creator", "user": map[string]any{"id": int64(7001), "is_bot": true, "first_name": "tgfake"}}
}

func TestSetChatTitleCountsRunes(t *testing.T) {
	s := chatInfoStand(t)
	// 128 runes are fine even when they take more bytes.
	title := strings.Repeat("й", 128)
	code, body := s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {title}})
	if code != 200 || body["result"] != true {
		t.Fatalf("128 runes: %d %v", code, body)
	}
	long := strings.Repeat("й", 129)
	code, body = s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {long}})
	if code != 400 || body["description"] != "Bad Request: chat title is too long" {
		t.Fatalf("129 runes: %d %v", code, body)
	}
	description := strings.Repeat("й", 255)
	code, body = s.call("setChatDescription", url.Values{"chat_id": {"-100"}, "description": {description}})
	if code != 200 {
		t.Fatalf("255 runes: %d %v", code, body)
	}
}

func TestSetChatTitleInPlainGroupAndChannel(t *testing.T) {
	s := chatInfoStand(t)
	for _, tc := range []struct{ id, typ string }{{"-200", "group"}, {"-300", "channel"}} {
		if err := s.fake.ConfigureChat(ChatConfiguration{
			Chat: botapi.ChatFullInfo{"id": integerOf(tc.id), "type": tc.typ, "title": "other"},
			Members: []botapi.ChatMember{
				{"status": "administrator", "user": map[string]any{"id": int64(7001), "is_bot": true, "first_name": "tgfake"}, "can_change_info": true},
			},
		}); err != nil {
			t.Fatal(err)
		}
		for _, method := range []string{"setChatTitle", "setChatDescription"} {
			code, body := s.call(method, url.Values{"chat_id": {tc.id}, "title": {"newer"}, "description": {"words"}})
			if code != 200 || body["result"] != true {
				t.Fatalf("%s in %s: %d %v", method, tc.typ, code, body)
			}
		}
	}
}
