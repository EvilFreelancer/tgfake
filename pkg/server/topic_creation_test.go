package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/EvilFreelancer/tgfake/pkg/botapi"
)

// callJSON posts a JSON body the way a Bot API library that speaks JSON does.
func callJSON(t *testing.T, s *stand, method string, body any) (int, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(s.srv.URL+"/bot123456:TOKEN/"+method, "application/json", strings.NewReader(string(raw)))
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	return resp.StatusCode, out
}

func configureTopicChat(t *testing.T, s *stand, id int64, typ string, forum bool, role string, right any) {
	t.Helper()
	member := botapi.ChatMember{"user": map[string]any{"id": s.fake.opts.BotID}, "status": role}
	if right != nil {
		member["can_manage_topics"] = right
	}
	err := s.fake.ConfigureChat(ChatConfiguration{Chat: botapi.ChatFullInfo{"id": id, "type": typ, "is_forum": forum, "username": "forum"}, Members: []botapi.ChatMember{member}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCreateForumTopicRefusals(t *testing.T) {
	for _, tc := range []struct {
		label, chat, typ, role string
		forum                  bool
		right                  any
		name, color, want      string
	}{
		{"missing chat", "", "supergroup", "creator", true, nil, "T", "", "chat_id is empty"},
		{"unknown", "-200", "supergroup", "creator", true, nil, "T", "", "chat not found"},
		{"non-forum", "-100", "supergroup", "creator", false, nil, "T", "", "the chat is not a forum"},
		{"private", "-100", "private", "creator", true, nil, "T", "", "the chat is not a forum"},
		{"channel", "-100", "channel", "creator", true, nil, "T", "", "the chat is not a forum"},
		{"group", "-100", "group", "creator", true, nil, "T", "", "the chat is not a forum"},
		{"member", "-100", "supergroup", "member", true, true, "T", "", "not enough rights to create a topic"},
		{"admin missing right", "-100", "supergroup", "administrator", true, nil, "T", "", "not enough rights to create a topic"},
		{"admin string right", "-100", "supergroup", "administrator", true, "true", "T", "", "not enough rights to create a topic"},
		{"empty", "-100", "supergroup", "creator", true, nil, "", "", "name must be non-empty"},
		{"long", "-100", "supergroup", "creator", true, nil, strings.Repeat("界", 129), "", "topic name is too long"},
		{"color", "-100", "supergroup", "creator", true, nil, "T", "1", "invalid icon color specified"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			s := newStand(t, Options{})
			configureTopicChat(t, s, -100, tc.typ, tc.forum, tc.role, tc.right)
			p := url.Values{"chat_id": {tc.chat}, "name": {tc.name}}
			if tc.color != "" {
				p.Set("icon_color", tc.color)
			}
			code, b := s.call("createForumTopic", p)
			if code != 400 || b["description"] != "Bad Request: "+tc.want || len(s.fake.Chat(-100).Messages) != 0 {
				t.Fatalf("create: %d %v", code, b)
			}
		})
	}
}

func TestCreateForumTopicPayloadAndRelay(t *testing.T) {
	s := newStand(t, Options{})
	configureTopicChat(t, s, -100, "supergroup", true, "creator", nil)
	name := strings.Repeat("界", 128)
	const emoji = "5312345678901234567"
	for i, color := range []int{0x6FB9F0, 0xFFD67E, 0xCB86DB, 0x8EEE98, 0xFF93B2, 0xFB6F5F} {
		code, b := s.call("createForumTopic", url.Values{"chat_id": {"@forum"}, "name": {name}, "icon_color": {strconv.Itoa(color)}, "icon_custom_emoji_id": {emoji}})
		if code != 200 {
			t.Fatalf("create: %d %v", code, b)
		}
		r := result(t, b)
		id := r["message_thread_id"]
		if r["name"] != name || r["icon_color"] != float64(color) || r["icon_custom_emoji_id"] != emoji {
			t.Fatal(r)
		}
		_, b = s.call("getUpdates", nil)
		u := b["result"].([]any)[i].(map[string]any)["message"].(map[string]any)
		payload := u["forum_topic_created"].(map[string]any)
		// The chat of a topic message says the supergroup has topics enabled.
		if chat := u["chat"].(map[string]any); chat["is_forum"] != true || chat["type"] != "supergroup" {
			t.Fatalf("chat of the creation message: %v", chat)
		}
		if u["text"] != nil || u["message_thread_id"] != id || u["message_id"] != id || u["is_topic_message"] != true || payload["name"] != name || payload["icon_custom_emoji_id"] != emoji || payload["icon_color"] != float64(color) {
			t.Fatal(u)
		}
	}
	for method, desc := range map[string]string{"forwardMessage": "Bad Request: the message can't be forwarded", "copyMessage": "Bad Request: the message can't be copied"} {
		code, b := s.call(method, url.Values{"chat_id": {"4242"}, "from_chat_id": {"-100"}, "message_id": {"2"}})
		if code != 400 || b["description"] != desc {
			t.Fatalf("%s: %d %v", method, code, b)
		}
	}
}

func TestCreateForumTopicEmptyIconColorIsOmitted(t *testing.T) {
	s := newStand(t, Options{})
	configureTopicChat(t, s, -100, "supergroup", true, "creator", nil)
	for label := range map[string]bool{"omitted": true, "explicit empty": true} {
		p := url.Values{"chat_id": {"-100"}, "name": {"Game " + label}}
		if label == "explicit empty" {
			p.Set("icon_color", "")
		}
		code, b := s.call("createForumTopic", p)
		if code != 200 {
			t.Fatalf("%s: %d %v", label, code, b)
		}
		if got := result(t, b)["icon_color"]; got != float64(0x6FB9F0) {
			t.Fatalf("%s icon color: %v", label, got)
		}
	}
}

func TestCreateForumTopicColorZeroIsStandDefault(t *testing.T) {
	s := newStand(t, Options{})
	configureTopicChat(t, s, -100, "supergroup", true, "creator", nil)
	// The Bot API server passes icon_color through to TDLib, which reads zero
	// as "no color chosen"; the stand answers with the color it picked.
	for label, send := range map[string]func() (int, map[string]any){
		"Form": func() (int, map[string]any) {
			return s.call("createForumTopic", url.Values{"chat_id": {"-100"}, "name": {"Form zero"}, "icon_color": {"0"}})
		},
		"JSON": func() (int, map[string]any) {
			return callJSON(t, s, "createForumTopic", map[string]any{"chat_id": -100, "name": "JSON zero", "icon_color": 0})
		},
	} {
		code, b := send()
		if code != 200 {
			t.Fatalf("%s: %d %v", label, code, b)
		}
		r := result(t, b)
		if r["icon_color"] != float64(0x6FB9F0) || r["name"] != label+" zero" {
			t.Fatalf("%s: %v", label, r)
		}
		if got := s.fake.Chat(-100).Messages[len(s.fake.Chat(-100).Messages)-1].ForumTopicCreated; got == nil || got.IconColor != 0x6FB9F0 {
			t.Fatalf("%s: creation message %+v", label, got)
		}
	}
	// A color that is not one the Bot API documents is still refused.
	if code, b := s.call("createForumTopic", url.Values{"chat_id": {"-100"}, "name": {"Odd color"}, "icon_color": {"1"}}); code != 400 {
		t.Fatalf("unknown color: %d %v", code, b)
	}
}

func TestCreateForumTopicNameCleaning(t *testing.T) {
	s := newStand(t, Options{})
	configureTopicChat(t, s, -100, "supergroup", true, "creator", nil)
	// A name made only of invisible characters is no name at all: Telegram
	// strips them before it reads the title, and the stand refuses instead of
	// showing a topic with an empty title.
	for _, name := range []string{"\u200b", "\u200b\u200c\u200d", "\u00a0", "\u3000", "\ufeff", " \n "} {
		pendingBefore := len(s.fake.Calls("getUpdates"))
		code, b := s.call("createForumTopic", url.Values{"chat_id": {"-100"}, "name": {name}})
		if code != 400 || b["description"] != "Bad Request: name must be non-empty" {
			t.Fatalf("%q: %d %v", name, code, b)
		}
		if chats := s.fake.Chat(-100); len(chats.Messages) != 0 || len(s.fake.Calls("getUpdates")) != pendingBefore {
			t.Fatalf("%q: stored a topic: %+v", name, chats)
		}
	}
	// Spaces, newlines and non-breaking spaces collapse into one space and the
	// result is trimmed, the way clean_name in TDLib prepares a title.
	for in, want := range map[string]string{
		"a\nb":            "a b",
		"a  \n b":         "a b",
		"  Game   Night ": "Game Night",
		"a\u00a0\u00a0b":  "a b",
		"a\u200ab":        "a b",
		" a\n\nb ":        "a b",
	} {
		code, b := s.call("createForumTopic", url.Values{"chat_id": {"-100"}, "name": {in}})
		if code != 200 {
			t.Fatalf("%q: %d %v", in, code, b)
		}
		if got := result(t, b)["name"]; got != want {
			t.Fatalf("%q became %q, want %q", in, got, want)
		}
	}
	// The documented over-128 rule stays a refusal rather than a truncation.
	long := strings.Repeat("界", 129)
	if code, b := s.call("createForumTopic", url.Values{"chat_id": {"-100"}, "name": {long}}); code != 400 || b["description"] != "Bad Request: topic name is too long" {
		t.Fatalf("long name: %d %v", code, b)
	}
}

func TestCreateForumTopicEmojiIDZeroIsOmitted(t *testing.T) {
	s := newStand(t, Options{})
	configureTopicChat(t, s, -100, "supergroup", true, "creator", nil)
	for label, send := range map[string]func() (int, map[string]any){
		"form": func() (int, map[string]any) {
			return s.call("createForumTopic", url.Values{"chat_id": {"-100"}, "name": {"Form emoji"}, "icon_custom_emoji_id": {"0"}})
		},
		"JSON": func() (int, map[string]any) {
			return callJSON(t, s, "createForumTopic", map[string]any{"chat_id": -100, "name": "JSON emoji", "icon_custom_emoji_id": 0})
		},
	} {
		code, b := send()
		if code != 200 {
			t.Fatalf("%s: %d %v", label, code, b)
		}
		if _, ok := result(t, b)["icon_custom_emoji_id"]; ok {
			t.Fatalf("%s: result carries the field: %v", label, result(t, b))
		}
		_, b = s.call("getUpdates", nil)
		update := b["result"].([]any)
		payload := update[len(update)-1].(map[string]any)["message"].(map[string]any)["forum_topic_created"].(map[string]any)
		if _, ok := payload["icon_custom_emoji_id"]; ok {
			t.Fatalf("%s: creation message carries the field: %v", label, payload)
		}
	}
	// A real custom emoji id is still echoed, as the number it is.
	const emoji = "5312345678901234567"
	code, b := callJSON(t, s, "createForumTopic", map[string]any{"chat_id": -100, "name": "Real emoji", "icon_custom_emoji_id": 5312345678901234567})
	if code != 200 || result(t, b)["icon_custom_emoji_id"] != emoji {
		t.Fatalf("real emoji: %d %v", code, b)
	}
	// The field is read as a number, so a value that is not one names no emoji.
	if code, b := s.call("createForumTopic", url.Values{"chat_id": {"-100"}, "name": {"Text emoji"}, "icon_custom_emoji_id": {"not-a-number"}}); code != 200 {
		t.Fatalf("text emoji: %d %v", code, b)
	} else if _, ok := result(t, b)["icon_custom_emoji_id"]; ok {
		t.Fatalf("text emoji kept: %v", result(t, b))
	}
}

func TestCreateForumTopicAllocation(t *testing.T) {
	s := newStand(t, Options{})
	setup := func(id int64) { configureTopicChat(t, s, id, "supergroup", true, "creator", nil) }
	setup(-100)
	setup(-200)
	s.call("sendMessage", url.Values{"chat_id": {"-100"}, "message_thread_id": {"2"}, "text": {"fixture"}})
	setup(-100)
	const n = 12
	responses := make([]map[string]any, n)
	var wg sync.WaitGroup
	for i := range responses {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, responses[i] = s.call("createForumTopic", url.Values{"chat_id": {"-100"}, "name": {"Same"}})
		}(i)
	}
	wg.Wait()
	seen := map[int]bool{}
	for _, b := range responses {
		id := int(result(t, b)["message_thread_id"].(float64))
		if id <= 2 || seen[id] {
			t.Fatalf("duplicate or reserved %d", id)
		}
		seen[id] = true
	}
	setup(-100)
	if len(s.fake.Chat(-100).Messages) != n+1 {
		t.Fatal("topic history lost")
	}
	checkFresh := func(id string) {
		_, b := s.call("createForumTopic", url.Values{"chat_id": {id}, "name": {"Fresh"}})
		if result(t, b)["message_thread_id"] != float64(2) {
			t.Fatal(b)
		}
	}
	checkFresh("-200")
	s.fake.Reset()
	setup(-100)
	checkFresh("-100")
}

func TestCreateForumTopicDisconnect(t *testing.T) {
	for _, after := range []bool{false, true} {
		t.Run(fmt.Sprint(after), func(t *testing.T) {
			s := newStand(t, Options{})
			configureTopicChat(t, s, -100, "supergroup", true, "creator", nil)
			code, b := s.sim("POST", "/sim/fault", map[string]any{"method": "createForumTopic", "disconnect": true, "after_apply": after, "times": 1})
			if code != 200 {
				t.Fatal(b)
			}
			resp, err := http.PostForm(s.srv.URL+"/bot123456:TOKEN/createForumTopic", url.Values{"chat_id": {"-100"}, "name": {"Lost"}})
			if err == nil {
				_ = resp.Body.Close()
				t.Fatalf("got response %d", resp.StatusCode)
			}
			calls := s.fake.Calls("createForumTopic")
			if len(calls) != 1 || calls[0].Applied != after || calls[0].ResponseSent || calls[0].Status != 0 || calls[0].Fault == nil {
				t.Fatal(calls)
			}
			v := s.fake.Chat(-100)
			want := 0
			if after {
				want = 1
			}
			if len(v.Messages) != want || strings.Contains(v.Text(), "[topic created: Lost]") != after {
				t.Fatal(v)
			}
		})
	}
}

func TestCreateForumTopicMessageCannotBeEdited(t *testing.T) {
	s := newStand(t, Options{})
	configureTopicChat(t, s, -100, "supergroup", true, "creator", nil)
	_, b := s.call("createForumTopic", url.Values{"chat_id": {"-100"}, "name": {"Game"}})
	id := strconv.Itoa(int(result(t, b)["message_thread_id"].(float64)))
	for _, tc := range []struct {
		method string
		params url.Values
	}{
		{"editMessageText", url.Values{"chat_id": {"-100"}, "message_id": {id}, "text": {"changed"}}},
		{"editMessageReplyMarkup", url.Values{"chat_id": {"-100"}, "message_id": {id}, "reply_markup": {`{"inline_keyboard":[[{"text":"Go","callback_data":"go"}]]}`}}},
	} {
		code, body := s.call(tc.method, tc.params)
		if code != 400 || body["description"] != "Bad Request: message can't be edited" {
			t.Fatalf("%s: %d %v", tc.method, code, body)
		}
	}
}

func TestCreateForumTopicMessageCannotBeEditedThroughSimulation(t *testing.T) {
	s := newStand(t, Options{})
	configureTopicChat(t, s, -100, "supergroup", true, "creator", nil)
	_, b := s.call("createForumTopic", url.Values{"chat_id": {"-100"}, "name": {"Game"}})
	id := int(result(t, b)["message_thread_id"].(float64))

	s.fake.mu.Lock()
	pendingBefore := len(s.fake.pending)
	s.fake.mu.Unlock()
	code, body := s.sim("POST", "/sim/message/edit", IncomingMessageEdit{ChatID: -100, MessageID: id, Text: "changed"})
	if code == 200 {
		t.Fatalf("simulation edit succeeded: %d %v", code, body)
	}

	s.fake.mu.Lock()
	stored := s.fake.chats[-100].byID[id]
	pendingAfter := len(s.fake.pending)
	s.fake.mu.Unlock()
	if stored == nil || stored.msg.ForumTopicCreated == nil || stored.msg.Text != "" || stored.edited || pendingAfter != pendingBefore {
		t.Fatalf("opener changed or update queued: %#v, updates %d -> %d", stored, pendingBefore, pendingAfter)
	}
}

func TestCreateForumTopicMessageCannotBeDeleted(t *testing.T) {
	s := newStand(t, Options{})
	configureTopicChat(t, s, -100, "supergroup", true, "creator", nil)
	_, b := s.call("createForumTopic", url.Values{"chat_id": {"-100"}, "name": {"Game"}})
	opener := strconv.Itoa(int(result(t, b)["message_thread_id"].(float64)))
	_, b = s.call("sendMessage", url.Values{"chat_id": {"-100"}, "message_thread_id": {opener}, "text": {"first post"}})
	post := strconv.Itoa(int(result(t, b)["message_id"].(float64)))

	code, body := s.call("deleteMessage", url.Values{"chat_id": {"-100"}, "message_id": {opener}})
	if code != 400 || body["description"] != "Bad Request: message can't be deleted" {
		t.Fatalf("single delete of the opener: %d %v", code, body)
	}
	if view := s.fake.Chat(-100); !strings.Contains(view.Text(), "[topic created: Game]") || len(view.Messages) != 2 {
		t.Fatalf("opener was deleted: %s", view.Text())
	}

	// A bulk delete names the opener and an ordinary post: Telegram refuses the
	// whole call, so the post stays too.
	code, body = s.call("deleteMessages", url.Values{"chat_id": {"-100"}, "message_ids": {"[" + opener + "," + post + "]"}})
	if code != 400 || body["description"] != "Bad Request: message can't be deleted" {
		t.Fatalf("bulk delete with the opener: %d %v", code, body)
	}
	if view := s.fake.Chat(-100); strings.Contains(view.Text(), "deleted") || len(view.Messages) != 2 || view.Messages[1].Deleted {
		t.Fatalf("bulk delete removed a message: %+v", view.Messages)
	}

	// The post itself is still deletable, and the topic history stays.
	if code, body := s.call("deleteMessage", url.Values{"chat_id": {"-100"}, "message_id": {post}}); code != 200 {
		t.Fatalf("delete the post: %d %v", code, body)
	}
	if code, body := s.call("deleteMessages", url.Values{"chat_id": {"-100"}, "message_ids": {"[" + opener + ",999]"}}); code != 400 {
		t.Fatalf("bulk delete skipping a missing id: %d %v", code, body)
	}
	if view := s.fake.Chat(-100); !strings.Contains(view.Text(), "[topic created: Game]") {
		t.Fatalf("topic history lost: %s", view.Text())
	}
}
