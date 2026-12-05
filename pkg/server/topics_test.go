package server

import (
	"fmt"
	"net/url"
	"testing"
)

func TestIncomingForumTopicMessage(t *testing.T) {
	s := newStand(t, Options{})
	code, body := s.sim("POST", "/sim/message", IncomingMessage{ChatID: -100, ChatType: "supergroup", Text: "topic", MessageThreadID: 77, IsTopicMessage: true})
	if code != 200 {
		t.Fatalf("topic: %d %v", code, body)
	}
	s.fake.mu.Lock()
	message := s.fake.pending[0].Message
	s.fake.mu.Unlock()
	if message.MessageThreadID != 77 || !message.IsTopicMessage {
		t.Fatalf("message: %#v", message)
	}
}

// forumStand configures chat -100 as a forum supergroup.
func forumStand(t *testing.T, forum bool) *stand {
	t.Helper()
	s := newStand(t, Options{})
	code, body := s.sim("POST", "/sim/chat/configure", map[string]any{"chat": map[string]any{"id": -100, "type": "supergroup", "title": "Forum", "is_forum": forum}})
	if code != 200 {
		t.Fatalf("configure: %d %v", code, body)
	}
	return s
}

func topicFields(t *testing.T, message any) (any, any) {
	t.Helper()
	m, ok := message.(map[string]any)
	if !ok {
		t.Fatalf("not a message: %#v", message)
	}
	return m["message_thread_id"], m["is_topic_message"]
}

func TestSendMessageToForumTopicKeepsTopicInCallback(t *testing.T) {
	s := forumStand(t, true)
	code, body := s.call("sendMessage", url.Values{
		"chat_id":           {"-100"},
		"message_thread_id": {"11"},
		"text":              {"Lobby"},
		"reply_markup":      {`{"inline_keyboard":[[{"text":"Join","callback_data":"join"}]]}`},
	})
	if code != 200 {
		t.Fatalf("sendMessage: %d %v", code, body)
	}
	thread, topic := topicFields(t, body["result"])
	if thread != float64(11) || topic != true {
		t.Fatalf("sent: thread %v, topic %v", thread, topic)
	}
	messageID := body["result"].(map[string]any)["message_id"]
	if code, body := s.sim("POST", "/sim/callback", map[string]any{"chat_id": -100, "message_id": messageID, "label": "Join"}); code != 200 {
		t.Fatalf("callback: %d %v", code, body)
	}
	_, updates := s.call("getUpdates", url.Values{})
	list, _ := updates["result"].([]any)
	if len(list) != 1 {
		t.Fatalf("updates: %v", updates)
	}
	query, _ := list[0].(map[string]any)["callback_query"].(map[string]any)
	thread, topic = topicFields(t, query["message"])
	if thread != float64(11) || topic != true {
		t.Fatalf("callback message: thread %v, topic %v", thread, topic)
	}
}

func TestSendMessageToForumGeneralHasNoTopic(t *testing.T) {
	s := forumStand(t, true)
	code, body := s.call("sendMessage", url.Values{"chat_id": {"-100"}, "text": {"General"}})
	if code != 200 {
		t.Fatalf("sendMessage: %d %v", code, body)
	}
	if thread, topic := topicFields(t, body["result"]); thread != nil || topic != nil {
		t.Fatalf("general: thread %v, topic %v", thread, topic)
	}
}

func TestEditMessageTextKeepsForumTopic(t *testing.T) {
	s := forumStand(t, true)
	_, sent := s.call("sendMessage", url.Values{"chat_id": {"-100"}, "message_thread_id": {"11"}, "text": {"Lobby"}})
	messageID := fmt.Sprint(sent["result"].(map[string]any)["message_id"])
	code, body := s.call("editMessageText", url.Values{"chat_id": {"-100"}, "message_id": {messageID}, "text": {"Lobby, 2 players"}})
	if code != 200 {
		t.Fatalf("editMessageText: %d %v", code, body)
	}
	if thread, topic := topicFields(t, body["result"]); thread != float64(11) || topic != true {
		t.Fatalf("edited: thread %v, topic %v", thread, topic)
	}
}

func TestSendMessageThreadOutsideForumIsNotATopic(t *testing.T) {
	s := forumStand(t, false)
	code, body := s.call("sendMessage", url.Values{"chat_id": {"-100"}, "message_thread_id": {"11"}, "text": {"Plain"}})
	if code != 200 {
		t.Fatalf("sendMessage: %d %v", code, body)
	}
	if _, topic := topicFields(t, body["result"]); topic != nil {
		t.Fatalf("non-forum: is_topic_message %v", topic)
	}
}

func TestChatSnapshotShowsForumTopic(t *testing.T) {
	s := forumStand(t, true)
	if code, body := s.sim("POST", "/sim/message", IncomingMessage{ChatID: -100, Text: "Enter", MessageThreadID: 11, IsTopicMessage: true}); code != 200 {
		t.Fatalf("incoming: %d %v", code, body)
	}
	s.call("sendMessage", url.Values{"chat_id": {"-100"}, "message_thread_id": {"11"}, "text": {"Lobby"}})
	s.call("sendMessage", url.Values{"chat_id": {"-100"}, "text": {"General"}})
	code, body := s.sim("GET", "/sim/chat/-100", nil)
	if code != 200 {
		t.Fatalf("snapshot: %d %v", code, body)
	}
	messages, _ := body["messages"].([]any)
	if len(messages) != 3 {
		t.Fatalf("messages: %v", body["messages"])
	}
	want := []struct{ thread, topic any }{{float64(11), true}, {float64(11), true}, {nil, nil}}
	for i, w := range want {
		if thread, topic := topicFields(t, messages[i]); thread != w.thread || topic != w.topic {
			t.Fatalf("message %d: thread %v, topic %v", i, thread, topic)
		}
	}
}

func TestSendMessageReplyForumTopic(t *testing.T) {
	for _, tc := range []struct {
		name, explicit string
		want           float64
	}{
		{"inherit", "", 11}, {"override", "22", 22},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := forumStand(t, true)
			code, parent := s.call("sendMessage", url.Values{"chat_id": {"-100"}, "message_thread_id": {"11"}, "text": {"Lobby"}})
			if code != 200 {
				t.Fatalf("parent: %d %v", code, parent)
			}
			parentID := parent["result"].(map[string]any)["message_id"]
			params := url.Values{"chat_id": {"-100"}, "text": {"Reply"}, "reply_parameters": {fmt.Sprintf(`{"message_id":%v}`, parentID)}, "reply_markup": {`{"inline_keyboard":[[{"text":"Join","callback_data":"join"}]]}`}}
			if tc.explicit != "" {
				params.Set("message_thread_id", tc.explicit)
			}
			code, reply := s.call("sendMessage", params)
			if code != 200 {
				t.Fatalf("reply: %d %v", code, reply)
			}
			if thread, topic := topicFields(t, reply["result"]); thread != tc.want || topic != true {
				t.Errorf("reply: thread %v, topic %v; want %v, true", thread, topic, tc.want)
			}
			id := reply["result"].(map[string]any)["message_id"]
			if code, body := s.sim("POST", "/sim/callback", map[string]any{"chat_id": -100, "message_id": id, "label": "Join"}); code != 200 {
				t.Fatalf("callback: %d %v", code, body)
			}
			_, updates := s.call("getUpdates", url.Values{})
			list, _ := updates["result"].([]any)
			if len(list) != 1 {
				t.Fatalf("updates: %v", updates)
			}
			query, _ := list[0].(map[string]any)["callback_query"].(map[string]any)
			if thread, topic := topicFields(t, query["message"]); thread != tc.want || topic != true {
				t.Errorf("callback: thread %v, topic %v; want %v, true", thread, topic, tc.want)
			}
		})
	}
}
