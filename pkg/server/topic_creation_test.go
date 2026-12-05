package server

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/EvilFreelancer/tgfake/pkg/botapi"
)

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
