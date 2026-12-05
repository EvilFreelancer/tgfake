package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/iotest"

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

func pendingCount(s *stand) int {
	s.fake.mu.Lock()
	defer s.fake.mu.Unlock()
	return len(s.fake.pending)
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
}

// An unchanged title is a silent success in Telegram: no error, no service
// message, no state change. Equality is checked after cleaning, so "mods "
// against "mods" is a no-op.
func TestSetChatTitleUnchangedIsSilentSuccess(t *testing.T) {
	s := chatInfoStand(t)
	for _, title := range []string{"mods", "mods ", "  mods", "mods\n"} {
		before := pendingCount(s)
		code, body := s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {title}})
		if code != 200 || body["result"] != true {
			t.Fatalf("unchanged title %q: %d %v", title, code, body)
		}
		if after := pendingCount(s); after != before {
			t.Fatalf("unchanged title %q emitted %d updates", title, after-before)
		}
		if got := chatResult(t, s, "-100")["title"]; got != "mods" {
			t.Fatalf("unchanged title %q changed the title to %v", title, got)
		}
		if msgs := len(s.fake.Chat(-100).Messages); msgs != 0 {
			t.Fatalf("unchanged title %q added %d transcript messages", title, msgs)
		}
	}
}

// Telegram cleans titles instead of refusing them: whitespace runs collapse
// to one space, the result is trimmed and truncated to 128 runes.
func TestSetChatTitleCleaning(t *testing.T) {
	s := chatInfoStand(t)
	code, body := s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {"  new\u2800\nmods\u00a0\u00a0group  "}})
	if code != 200 || body["result"] != true {
		t.Fatalf("cleaned rename: %d %v", code, body)
	}
	if got := chatResult(t, s, "-100")["title"]; got != "new mods group" {
		t.Fatalf("cleaned title = %q", got)
	}
	long := strings.Repeat("й", 129)
	code, body = s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {long}})
	if code != 200 || body["result"] != true {
		t.Fatalf("overlong title must be truncated, not refused: %d %v", code, body)
	}
	if got := chatResult(t, s, "-100")["title"]; got != strings.Repeat("й", 128) {
		t.Fatalf("truncated title length = %d runes", len([]rune(stringOf(got))))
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
	if pending := pendingCount(s); pending != 0 {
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

func TestSetChatDescriptionRejectsInvalidJSONBody(t *testing.T) {
	for _, tc := range []struct {
		name        string
		body        io.Reader
		code        int
		description string
	}{
		{"oversized", strings.NewReader(`{"description":"` + strings.Repeat("x", 4<<20) + `"}`), 413, "Request Entity Too Large: too many parameters"},
		{"malformed", strings.NewReader(`{"description":`), 400, "Bad Request"},
		{"read error", io.MultiReader(strings.NewReader(`{}`), iotest.ErrReader(io.ErrUnexpectedEOF)), 400, "Bad Request"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := chatInfoStand(t)
			if code, body := s.call("setChatDescription", url.Values{"chat_id": {"-100"}, "description": {"original"}}); code != 200 {
				t.Fatalf("setup: %d %v", code, body)
			}
			req := httptest.NewRequest(http.MethodPost, "/bot1/setChatDescription?chat_id=-100", tc.body)
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			s.fake.Handler().ServeHTTP(w, req)
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if w.Code != tc.code || body["ok"] != false || body["error_code"] != float64(tc.code) || body["description"] != tc.description {
				t.Errorf("response: %d %v", w.Code, body)
			}
			if got := chatResult(t, s, "-100")["description"]; got != "original" {
				t.Errorf("description = %v, want original", got)
			}
			if n := pendingCount(s); n != 0 {
				t.Errorf("got %d updates, want none", n)
			}
		})
	}
}

// An overlong description is truncated to 255 runes, as in Telegram.
func TestSetChatDescriptionTruncation(t *testing.T) {
	s := chatInfoStand(t)
	long := strings.Repeat("й", 256)
	code, body := s.call("setChatDescription", url.Values{"chat_id": {"-100"}, "description": {long}})
	if code != 200 || body["result"] != true {
		t.Fatalf("overlong description must be truncated, not refused: %d %v", code, body)
	}
	got, _ := chatResult(t, s, "-100")["description"].(string)
	if got != strings.Repeat("й", 255) {
		t.Fatalf("description runes = %d", len([]rune(got)))
	}
	exact := strings.Repeat("x", 255)
	code, body = s.call("setChatDescription", url.Values{"chat_id": {"-100"}, "description": {exact}})
	if code != 200 {
		t.Fatalf("255 runes: %d %v", code, body)
	}
}

func TestSetChatTitleAndDescriptionRefusals(t *testing.T) {
	s := chatInfoStand(t)
	for _, tc := range []struct {
		name, method, title, description, want string
	}{
		{"description not modified when empty", "setChatDescription", "", "", "Bad Request: chat description is not modified"},
		{"empty title", "setChatTitle", "", "", "Bad Request: title must be non-empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			form := url.Values{"chat_id": {"-100"}}
			if tc.method == "setChatTitle" {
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
	// A whitespace-only title cleans to empty and is refused the same way.
	code, body := s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {"  \t\n "}})
	if code != 400 || body["description"] != "Bad Request: title must be non-empty" {
		t.Fatalf("whitespace title: %d %v", code, body)
	}
	// An unchanged non-empty description is refused.
	s.call("setChatDescription", url.Values{"chat_id": {"-100"}, "description": {"same"}})
	code, body = s.call("setChatDescription", url.Values{"chat_id": {"-100"}, "description": {"same"}})
	if code != 400 || body["description"] != "Bad Request: chat description is not modified" {
		t.Fatalf("unchanged description: %d %v", code, body)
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
		// An unparseable chat_id is a chat not found, not an empty id.
		code, body = s.call(method, url.Values{"chat_id": {"garbage"}, "title": {"x"}, "description": {"x"}})
		if code != 400 || body["description"] != "Bad Request: chat not found" {
			t.Fatalf("%s unparseable chat: %d %v", method, code, body)
		}
		// An unknown username is a chat not found too.
		code, body = s.call(method, url.Values{"chat_id": {"@nosuchchat"}, "title": {"x"}, "description": {"x"}})
		if code != 400 || body["description"] != "Bad Request: chat not found" {
			t.Fatalf("%s unknown username: %d %v", method, code, body)
		}
	}
	// Private chats carry no title or description, each method with its own text.
	s.sim("POST", "/sim/message", map[string]any{"chat_id": 4242, "text": "hi"})
	code, body := s.call("setChatTitle", url.Values{"chat_id": {"4242"}, "title": {"x"}})
	if code != 400 || body["description"] != "Bad Request: can't change private chat title" {
		t.Fatalf("private title: %d %v", code, body)
	}
	code, body = s.call("setChatTitle", url.Values{"chat_id": {"4242"}, "title": {""}})
	if code != 400 || body["description"] != "Bad Request: title must be non-empty" {
		t.Fatalf("empty private title: %d %v", code, body)
	}
	code, body = s.call("setChatDescription", url.Values{"chat_id": {"4242"}, "description": {"x"}})
	if code != 400 || body["description"] != "Bad Request: can't change private chat description" {
		t.Fatalf("private description: %d %v", code, body)
	}
}

// Configured public usernames resolve like they do in getChat.
func TestSetChatTitleByUsername(t *testing.T) {
	s := chatInfoStand(t)
	s.fake.mu.Lock()
	s.fake.chats[-100].info["username"] = "modsgroup"
	s.fake.mu.Unlock()
	for _, method := range []string{"setChatTitle", "setChatDescription"} {
		code, body := s.call(method, url.Values{"chat_id": {"@modsgroup"}, "title": {"by username"}, "description": {"by username"}})
		if code != 200 || body["result"] != true {
			t.Fatalf("%s by username: %d %v", method, code, body)
		}
	}
	if got := chatResult(t, s, "-100")["title"]; got != "by username" {
		t.Fatalf("title = %v", got)
	}
	if got := chatResult(t, s, "-100")["description"]; got != "by username" {
		t.Fatalf("description = %v", got)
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
	if code != 400 || body["description"] != "Bad Request: not enough rights to set chat description" {
		t.Fatalf("description rights: %d %v", code, body)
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

// A bare "@" carries no username at all. TDLib's search_public_dialog
// (DialogManager.cpp:3330-3337) rejects an empty lookup name before any
// comparison, and the Bot API answers its standard chat-not-found refusal.
// The resolver must never match it against a chat with an empty username.
func TestSetChatInfoBareAtUsername(t *testing.T) {
	s := chatInfoStand(t)
	// The configured supergroup has no username: a bare "@" must not find it.
	for _, method := range []string{"setChatTitle", "setChatDescription"} {
		before := pendingCount(s)
		code, body := s.call(method, url.Values{"chat_id": {"@"}, "title": {"new"}, "description": {"new"}})
		if code != 400 || body["description"] != "Bad Request: chat not found" {
			t.Errorf("%s bare @: %d %v", method, code, body)
		}
		if after := pendingCount(s); after != before {
			t.Errorf("%s bare @ emitted %d updates", method, after-before)
		}
	}
	if got := chatResult(t, s, "-100")["title"]; got != "mods" {
		t.Fatalf("bare @ renamed the chat to %v", got)
	}
	if _, present := chatResult(t, s, "-100")["description"]; present {
		t.Fatal("bare @ set a description")
	}
}

// TDLib applies clean_input_string (misc.cpp:76-134) to both setters at the
// request layer, before the manager normalizes: control characters other
// than '\n' become spaces, '\r' is removed and U+2028-U+202E - including
// RTLO - are dropped entirely.
func TestSetChatInfoRequestLevelCleaning(t *testing.T) {
	s := chatInfoStand(t)
	// Descriptions preserve internal spacing, so the tab-to-space mapping is
	// observable there; a form feed maps the same way.
	code, body := s.call("setChatDescription", url.Values{"chat_id": {"-100"}, "description": {"a\tb"}})
	if code != 200 || chatResult(t, s, "-100")["description"] != "a b" {
		t.Fatalf("tab in description: %d %v, got %q", code, body, chatResult(t, s, "-100")["description"])
	}
	code, body = s.call("setChatDescription", url.Values{"chat_id": {"-100"}, "description": {"c\fd"}})
	if code != 200 || chatResult(t, s, "-100")["description"] != "c d" {
		t.Fatalf("form feed in description: %d %v, got %q", code, body, chatResult(t, s, "-100")["description"])
	}
	// RTLO never survives the request layer, visible text or not.
	code, body = s.call("setChatDescription", url.Values{"chat_id": {"-100"}, "description": {"a\u202eb"}})
	if code != 200 || chatResult(t, s, "-100")["description"] != "ab" {
		t.Fatalf("RTLO in description: %d %v, got %q", code, body, chatResult(t, s, "-100")["description"])
	}
	code, body = s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {"a\u202eb"}})
	if code != 200 || chatResult(t, s, "-100")["title"] != "ab" {
		t.Fatalf("RTLO in title: %d %v, got %q", code, body, chatResult(t, s, "-100")["title"])
	}
}

// clean_input_string returns false for input that is not valid UTF-8 and
// TDLib fails the request; the Bot API prefixes the TDLib error with its
// "Bad Request" prefix and lowercases its first letter.
func TestSetChatInfoInvalidUTF8(t *testing.T) {
	s := chatInfoStand(t)
	for _, method := range []string{"setChatTitle", "setChatDescription"} {
		form := url.Values{"chat_id": {"-100"}}
		if method == "setChatTitle" {
			form.Set("title", "bad\xffutf")
		} else {
			form.Set("description", "bad\xffutf")
		}
		before := pendingCount(s)
		code, body := s.call(method, form)
		if code != 400 || body["description"] != "Bad Request: strings must be encoded in UTF-8" {
			t.Errorf("%s invalid utf8: %d %v", method, code, body)
		}
		if after := pendingCount(s); after != before {
			t.Errorf("%s invalid utf8 emitted %d updates", method, after-before)
		}
	}
	if got := chatResult(t, s, "-100")["title"]; got != "mods" {
		t.Fatalf("invalid utf8 renamed the chat to %v", got)
	}
}

func TestSetChatTitleCountsRunes(t *testing.T) {
	s := chatInfoStand(t)
	// 128 runes are fine even when they take more bytes.
	title := strings.Repeat("й", 128)
	code, body := s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {title}})
	if code != 200 || body["result"] != true {
		t.Fatalf("128 runes: %d %v", code, body)
	}
	if got := chatResult(t, s, "-100")["title"]; got != title {
		t.Fatalf("128-rune title = %q", got)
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
	_, body := s.call("getUpdates", nil)
	got := updates(t, body)
	if len(got) != 2 || got[0]["message"] == nil || got[1]["message"] != nil {
		t.Fatalf("rename envelopes: %v", got)
	}
	post, _ := got[1]["channel_post"].(map[string]any)
	from, _ := post["from"].(map[string]any)
	if post["new_chat_title"] != "newer" || from["is_bot"] != true {
		t.Fatalf("channel rename: %v", post)
	}
}

func TestSetChatTitleServiceMessageCannotBeEdited(t *testing.T) {
	s := chatInfoStand(t)
	code, body := s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {"renamed"}})
	if code != 200 || body["result"] != true {
		t.Fatalf("setChatTitle: %d %v", code, body)
	}
	for _, tc := range []struct {
		method string
		params url.Values
	}{
		{"editMessageText", url.Values{"chat_id": {"-100"}, "message_id": {"1"}, "text": {"changed"}}},
		{"editMessageReplyMarkup", url.Values{"chat_id": {"-100"}, "message_id": {"1"}, "reply_markup": {`{"inline_keyboard":[[{"text":"Go","callback_data":"go"}]]}`}}},
	} {
		code, body := s.call(tc.method, tc.params)
		if code != 400 || body["description"] != "Bad Request: message can't be edited" {
			t.Fatalf("%s: %d %v", tc.method, code, body)
		}
	}
}

func TestSetChatTitleBoundaryAndInvisibleCharacters(t *testing.T) {
	s := chatInfoStand(t)
	prefix := strings.Repeat("a", 127)
	for i, tc := range []struct {
		input, want string
		count       int
	}{
		{prefix + " b", prefix, 1}, {prefix, prefix, 1}, {"a\u200cb\u200dc", "a\u200cb\u200dc", 2},
	} {
		code, body := s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {tc.input}})
		if code != 200 || body["result"] != true || chatResult(t, s, "-100")["title"] != tc.want || pendingCount(s) != tc.count {
			t.Errorf("rename %d: %d %v, want title %q and %d updates", i, code, body, tc.want, tc.count)
		}
	}
	code, body := s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {"\u200b"}})
	if code != 400 || body["description"] != "Bad Request: title must be non-empty" {
		t.Fatalf("invisible title: %d %v", code, body)
	}
	if title, count := chatResult(t, s, "-100")["title"], pendingCount(s); title != "a\u200cb\u200dc" || count != 2 {
		t.Fatalf("after invisible title: stored %q, pending %d", title, count)
	}
	// The request-level clean_input_string (TDLib misc.cpp:76-134) removes
	// U+2028-U+202E outright, so RTLO never reaches the manager level, in
	// visible text or not.
	code, body = s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {"a\u202eb"}})
	if code != 200 || chatResult(t, s, "-100")["title"] != "ab" {
		t.Fatalf("visible RTLO: %d %v", code, body)
	}
	// Control characters other than '\n' map to a space at the request layer,
	// so NUL and form feed both become ordinary spaces and are then trimmed.
	code, body = s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {"\x00nul\x00"}})
	if code != 200 || chatResult(t, s, "-100")["title"] != "nul" {
		t.Fatalf("NUL trim: %d %v", code, body)
	}
	code, body = s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {"\fform\f"}})
	if code != 200 || chatResult(t, s, "-100")["title"] != "form" {
		t.Fatalf("form feed maps to a space: %d %v", code, body)
	}
}

func TestSetChatDescriptionWhitespace(t *testing.T) {
	s := chatInfoStand(t)
	// Whitespace-only input cleans to the already empty description, so Telegram
	// answers with the same not-modified refusal as for an explicit empty value.
	code, body := s.call("setChatDescription", url.Values{"chat_id": {"-100"}, "description": {"  "}})
	if code != 400 || body["description"] != "Bad Request: chat description is not modified" {
		t.Fatalf("whitespace-only empty description: %d %v", code, body)
	}
	code, body = s.call("setChatDescription", url.Values{"chat_id": {"-100"}, "description": {" about  the\ngroup  "}})
	if code != 200 || body["result"] != true || chatResult(t, s, "-100")["description"] != "about  the\ngroup" {
		t.Fatalf("meaningful whitespace: %d %v", code, body)
	}
	// Once a description exists, cleaned-empty input is a change and clears it.
	code, body = s.call("setChatDescription", url.Values{"chat_id": {"-100"}, "description": {"  "}})
	if code != 200 || body["result"] != true {
		t.Fatalf("clear with whitespace: %d %v", code, body)
	}
	if _, present := chatResult(t, s, "-100")["description"]; present {
		t.Fatal("whitespace-only input did not clear the description")
	}
}

func TestSetChatInfoMembership(t *testing.T) {
	s := chatInfoStand(t)
	for _, typ := range []string{"group", "supergroup", "channel"} {
		for _, tc := range []struct {
			status, method string
			code           int
			reason         string
		}{
			{"left", "setChatTitle", 403, "Forbidden: bot is not a member of the " + typ + " chat"},
			{"left", "setChatDescription", 403, "Forbidden: bot is not a member of the " + typ + " chat"},
			{"kicked", "setChatTitle", 403, "Forbidden: bot was kicked from the " + typ + " chat"},
			{"kicked", "setChatDescription", 403, "Forbidden: bot was kicked from the " + typ + " chat"},
			{"member", "setChatTitle", 400, "Bad Request: not enough rights to change chat title"},
			{"member", "setChatDescription", 400, "Bad Request: not enough rights to set chat description"},
		} {
			s.fake.mu.Lock()
			chat := s.fake.chats[-100]
			chat.typ = typ
			chat.members[7001] = userMember(s.fake.botUser())
			chat.members[7001]["status"] = tc.status
			s.fake.mu.Unlock()
			code, body := s.call(tc.method, url.Values{"chat_id": {"-100"}, "title": {"x"}, "description": {"x"}})
			if code != tc.code || body["description"] != tc.reason {
				t.Errorf("%s %s %s: %d %v, want %d %q", typ, tc.status, tc.method, code, body, tc.code, tc.reason)
			}
		}
	}
}

// TDLib expires a restricted member by until_date keeping the membership
// distinction (DialogParticipant.cpp:595-604): an expired restricted member
// becomes a plain member, an expired restricted non-member becomes left.
// A restricted non-member bot whose restriction has expired is therefore not
// in the chat and gets the 403 refusal, not the rights error.
func TestSetChatInfoExpiredRestrictedNonMember(t *testing.T) {
	past := int64(1000000) // long before the clock of the test stand
	for _, isMember := range []bool{false, true} {
		s := chatInfoStand(t)
		s.fake.mu.Lock()
		s.fake.chats[-100].members[7001] = map[string]any{
			"status": "restricted", "is_member": isMember, "until_date": past,
			"user": map[string]any{"id": int64(7001), "is_bot": true, "first_name": "tgfake"},
		}
		s.fake.mu.Unlock()
		for _, method := range []string{"setChatTitle", "setChatDescription"} {
			code, body := s.call(method, url.Values{"chat_id": {"-100"}, "title": {"x"}, "description": {"x"}})
			if !isMember {
				if code != 403 || body["description"] != "Forbidden: bot is not a member of the supergroup chat" {
					t.Errorf("%s expired restricted non-member: %d %v", method, code, body)
				}
			} else {
				want := "Bad Request: not enough rights to change chat title"
				if method == "setChatDescription" {
					want = "Bad Request: not enough rights to set chat description"
				}
				if code != 400 || body["description"] != want {
					t.Errorf("%s expired restricted member: %d %v, want %q", method, code, body, want)
				}
			}
		}
	}
}

// Access precedes validation: a bot outside the chat is refused with the
// membership error even when the new title would be empty.
func TestSetChatInfoAccessPrecedesValidation(t *testing.T) {
	for _, status := range []string{"left", "kicked"} {
		s := chatInfoStand(t)
		s.fake.mu.Lock()
		s.fake.chats[-100].members[7001] = userMember(s.fake.botUser())
		s.fake.chats[-100].members[7001]["status"] = status
		s.fake.mu.Unlock()
		want := "Forbidden: bot is not a member of the supergroup chat"
		if status == "kicked" {
			want = "Forbidden: bot was kicked from the supergroup chat"
		}
		code, body := s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {""}})
		if code != 403 || body["description"] != want {
			t.Errorf("%s empty title: %d %v, want %q", status, code, body, want)
		}
	}
}

func TestSetChatTitleChannelSubscription(t *testing.T) {
	for _, kind := range []string{"message", "channel_post"} {
		s := chatInfoStand(t)
		s.fake.mu.Lock()
		s.fake.chats[-100].typ = "channel"
		s.fake.mu.Unlock()
		s.call("getUpdates", url.Values{"allowed_updates": {`["` + kind + `"]`}})
		code, body := s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {"renamed"}})
		if code != 200 {
			t.Fatal(body)
		}
		_, body = s.call("getUpdates", nil)
		got := updates(t, body)
		if kind == "message" && len(got) != 0 || kind == "channel_post" && (len(got) != 1 || got[0][kind] == nil) {
			t.Fatalf("subscription %s: %v", kind, got)
		}
	}
}

func TestRelayRenameServiceMessage(t *testing.T) {
	for _, tc := range []struct{ method, reason string }{{"copyMessage", "Bad Request: the message can't be copied"}, {"forwardMessage", "Bad Request: the message can't be forwarded"}} {
		s := chatInfoStand(t)
		s.call("sendMessage", url.Values{"chat_id": {"-100"}, "text": {"before"}})
		s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {"renamed"}})
		s.call("sendMessage", url.Values{"chat_id": {"-100"}, "text": {"after"}})
		params := url.Values{"chat_id": {"42"}, "from_chat_id": {"-100"}, "message_id": {"2"}}
		code, body := s.call(tc.method, params)
		if code != 400 || body["description"] != tc.reason {
			t.Errorf("%s: %d %v", tc.method, code, body)
		}
		params.Del("message_id")
		params.Set("message_ids", "[1,2,3]")
		code, body = s.call(tc.method+"s", params)
		ids, _ := body["result"].([]any)
		msgs := s.fake.Chat(42).Messages
		if code != 200 || len(ids) != 2 || len(msgs) != 2 || msgs[0].Text != "before" || msgs[1].Text != "after" {
			t.Errorf("%ss: %d %v, transcript %v", tc.method, code, body, msgs)
		}

		params.Set("message_ids", "[2]")
		code, body = s.call(tc.method+"s", params)
		if code != 400 || body["description"] != "Bad Request: messages can't be forwarded" {
			t.Errorf("all-skipped %ss: %d %v", tc.method, code, body)
		}
	}
}

func TestChatMetadataInput(t *testing.T) {
	for _, tc := range []struct{ method, field, unused string }{{"setChatTitle", "title", "description"}, {"setChatDescription", "description", "title"}} {
		t.Run(tc.method+"/rawJSON", func(t *testing.T) {
			s := chatInfoStand(t)
			raw := `{"chat_id":-100,"` + tc.field + `":"` + "\xff" + `"}`
			resp, err := http.Post(s.srv.URL+"/bot1/"+tc.method, "application/json", strings.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			var body map[string]any
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != 400 || body["ok"] != false || body["error_code"] != float64(400) || body["description"] != "Bad Request: strings must be encoded in UTF-8" {
				t.Errorf("response: %d %v", resp.StatusCode, body)
			}
			chat := chatResult(t, s, "-100")
			if chat["title"] != "mods" || chat["description"] != nil || pendingCount(s) != 0 {
				t.Errorf("rejected request changed chat or updates: %v, %d pending", chat, pendingCount(s))
			}
		})
		t.Run(tc.method+"/unusedField", func(t *testing.T) {
			s := chatInfoStand(t)
			code, body := s.call(tc.method, url.Values{"chat_id": {"-100"}, tc.field: {"ok"}, tc.unused: {"\xff"}})
			if code != 200 || body["result"] != true || chatResult(t, s, "-100")[tc.field] != "ok" {
				t.Fatalf("unused field: %d %v", code, body)
			}
		})
	}
}

func TestChatMetadataCutoff(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"before trim", strings.Repeat(" ", 35000) + "suffix", ""},
		{"four-byte rune fits", strings.Repeat("\t", 34995) + "\r\u2028🍐x", "🍐"},
		{"next rune excluded", strings.Repeat(" ", 34996) + "🍐", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := chatInfoStand(t)
			code, body := s.call("setChatTitle", url.Values{"chat_id": {"-100"}, "title": {tc.input}})
			if tc.want == "" {
				if code != 400 || body["description"] != "Bad Request: title must be non-empty" || pendingCount(s) != 0 || chatResult(t, s, "-100")["title"] != "mods" {
					t.Fatalf("cutoff: %d %v", code, body)
				}
				return
			}
			if code != 200 || chatResult(t, s, "-100")["title"] != tc.want {
				t.Fatalf("cutoff: %d %v, want title %q", code, body, tc.want)
			}
		})
	}
}

func TestSetChatDescriptionFormAndMediaTypeParsing(t *testing.T) {
	for _, tc := range []struct {
		name, contentType, body, extraQuery string
		wantCode                            int
	}{
		{"mixed case JSON", "Application/JSON; charset=utf-8", `{"description":`, "", 400},
		{"JSON with malformed query", "application/json", "{}", "&description=%zz", 400},
		{"malformed form", "application/x-www-form-urlencoded", "description=%zz", "", 400},
		{"truncated multipart", "multipart/form-data; boundary=example", "--example\r\nContent-Disposition: form-data; name=\"description\"\r\n\r\npartial", "", 400},
		{"omitted form description", "application/x-www-form-urlencoded", "other=value", "", 200},
		{"omitted JSON description", "application/json", "{}", "", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := chatInfoStand(t)
			if code, body := s.call("setChatDescription", url.Values{"chat_id": {"-100"}, "description": {"original"}}); code != 200 {
				t.Fatalf("setup: %d %v", code, body)
			}
			target := "/bot1/setChatDescription?chat_id=-100" + tc.extraQuery
			req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", tc.contentType)
			w := httptest.NewRecorder()
			s.fake.Handler().ServeHTTP(w, req)
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if w.Code != tc.wantCode || (tc.wantCode == 400 && body["description"] != "Bad Request") {
				t.Errorf("response: %d %v, want %d", w.Code, body, tc.wantCode)
			}
			got := chatResult(t, s, "-100")["description"]
			if tc.wantCode == 400 && got != "original" {
				t.Errorf("description = %v, want original", got)
			}
			if tc.wantCode == 200 && got != nil {
				t.Errorf("description = %v, want cleared", got)
			}
			if n := pendingCount(s); n != 0 {
				t.Errorf("got %d updates, want none", n)
			}
			if tc.wantCode == 400 {
				s.fake.SetFault(Fault{Method: "setChatDescription", Code: 503, Times: 1})
				req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(tc.body))
				req.Header.Set("Content-Type", tc.contentType)
				w := httptest.NewRecorder()
				s.fake.Handler().ServeHTTP(w, req)
				if w.Code != 400 {
					t.Errorf("malformed request with fault: status = %d, want 400", w.Code)
				}
				code, _ := s.call("setChatDescription", url.Values{"chat_id": {"-100"}})
				if code != 503 {
					t.Errorf("scheduled fault status = %d, want 503", code)
				}
			}
		})
	}
}

func TestMalformedBodyDoesNotOverrideTokenValidation(t *testing.T) {
	s := newStand(t, Options{Token: "right"})
	s.fake.SetFault(Fault{Method: "setChatDescription", Code: 503, Times: 1})
	req := httptest.NewRequest(http.MethodPost, "/botwrong/setChatDescription?chat_id=-100", strings.NewReader("description=%zz"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	s.fake.Handler().ServeHTTP(w, req)
	if w.Code != 401 {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	if len(s.fake.Faults()) != 1 {
		t.Fatal("unauthorized request consumed fault")
	}
}
