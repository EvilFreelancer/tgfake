package server

import (
	"encoding/json"
	"fmt"
	"net/url"
	"testing"

	"github.com/EvilFreelancer/tgfake/pkg/botapi"
)

// pinStand is a supergroup the bot administers with can_pin_messages, with
// one member 42 who wrote the message the tests pin.
func pinStand(t *testing.T, botMember map[string]any) *stand {
	t.Helper()
	s := newStand(t, Options{BotID: 7001})
	if botMember == nil {
		botMember = map[string]any{"status": "administrator", "user": map[string]any{"id": int64(7001), "is_bot": true, "first_name": "tgfake"}, "can_pin_messages": true}
	}
	botMember["user"] = map[string]any{"id": int64(7001), "is_bot": true, "first_name": "tgfake"}
	err := s.fake.ConfigureChat(ChatConfiguration{
		Chat: botapi.ChatFullInfo{"id": int64(-100), "type": "supergroup", "title": "pins"},
		Members: []botapi.ChatMember{
			botMember,
			{"status": "member", "user": map[string]any{"id": int64(42), "is_bot": false, "first_name": "Bob"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func sendUserMessage(t *testing.T, s *stand, chatID int64, userID int64, text string) int {
	t.Helper()
	body := map[string]any{"chat_id": chatID, "user_id": userID, "text": text}
	if chatID < 0 {
		body["chat_type"] = "supergroup"
	}
	code, resp := s.sim("POST", "/sim/message", body)
	if code != 200 {
		t.Fatalf("sim message: %d %v", code, resp)
	}
	return int(resp["message_id"].(float64))
}

func pinnedOf(t *testing.T, s *stand, chatID string) map[string]any {
	t.Helper()
	code, body := s.call("getChat", url.Values{"chat_id": {chatID}})
	if code != 200 {
		t.Fatalf("getChat: %d %v", code, body)
	}
	chat := result(t, body)
	pinned, _ := chat["pinned_message"].(map[string]any)
	return pinned
}

func TestPinChatMessageHappyPath(t *testing.T) {
	s := pinStand(t, nil)
	msgID := sendUserMessage(t, s, -100, 42, "important")
	code, body := s.call("pinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(msgID)}, "disable_notification": {"true"}})
	if code != 200 || body["result"] != true {
		t.Fatalf("pin: %d %v", code, body)
	}
	pinned := pinnedOf(t, s, "-100")
	if pinned == nil || int(pinned["message_id"].(float64)) != msgID || pinned["text"] != "important" {
		t.Fatalf("getChat pinned_message: %#v", pinned)
	}
	// The service message is queued as an update: the bot is its sender and
	// pinned_message quotes the pinned one.
	_, upd := s.call("getUpdates", nil)
	batch := updates(t, upd)
	var svc map[string]any
	for _, u := range batch {
		if m, _ := u["message"].(map[string]any); m != nil && m["pinned_message"] != nil {
			svc = m
		}
	}
	if svc == nil {
		t.Fatalf("no pinned_message service update in %v", batch)
	}
	from, _ := svc["from"].(map[string]any)
	if int(from["id"].(float64)) != 7001 {
		t.Fatalf("service message sender: %#v", from)
	}
	quoted := svc["pinned_message"].(map[string]any)
	if int(quoted["message_id"].(float64)) != msgID || quoted["text"] != "important" {
		t.Fatalf("quoted pinned message: %#v", quoted)
	}
	if quoted["pinned_message"] != nil {
		t.Fatalf("the quote must not recurse: %#v", quoted)
	}
	// The transcript carries the service message in a recognizable form.
	view := s.fake.Chat(-100)
	found := false
	for _, m := range view.Messages {
		if m.PinnedMessageID == msgID {
			found = true
		}
	}
	if !found {
		t.Fatalf("ChatView has no pin service message: %#v", view.Messages)
	}
}

func TestPinRightsRefusals(t *testing.T) {
	for _, tc := range []struct {
		name   string
		member map[string]any
		want   string
	}{
		{"ordinary member", map[string]any{"status": "member"}, "Bad Request: CHAT_ADMIN_REQUIRED"},
		{"no bot membership", nil, "Bad Request: CHAT_ADMIN_REQUIRED"},
		{"administrator without can_pin_messages", map[string]any{"status": "administrator", "can_pin_messages": false}, "Bad Request: not enough rights to manage pinned messages in the chat"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			member := tc.member
			if tc.name == "no bot membership" {
				member = map[string]any{"status": "left"}
			}
			s := pinStand(t, member)
			msgID := sendUserMessage(t, s, -100, 42, "hi")
			code, body := s.call("pinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(msgID)}})
			if code != 400 || body["description"] != tc.want {
				t.Fatalf("pin: %d %v, want %q", code, body, tc.want)
			}
		})
	}
}

func TestPinCreatorBypassesRights(t *testing.T) {
	s := pinStand(t, map[string]any{"status": "creator"})
	msgID := sendUserMessage(t, s, -100, 42, "hi")
	code, body := s.call("pinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(msgID)}})
	if code != 200 || body["result"] != true {
		t.Fatalf("pin as creator: %d %v", code, body)
	}
}

func TestPinMessageNotFoundAndUnknownChat(t *testing.T) {
	s := pinStand(t, nil)
	msgID := sendUserMessage(t, s, -100, 42, "hi")
	for _, tc := range []struct {
		name, chatID, messageID, want string
	}{
		{"missing message", "-100", "999", "Bad Request: message to pin not found"},
		{"empty message id", "-100", "", "Bad Request: message to pin not found"},
		{"unknown chat", "-999", "1", "Bad Request: chat not found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			form := url.Values{"chat_id": {tc.chatID}}
			if tc.messageID != "" {
				form.Set("message_id", tc.messageID)
			}
			code, body := s.call("pinChatMessage", form)
			if code != 400 || body["description"] != tc.want {
				t.Fatalf("pin: %d %v, want %q", code, body, tc.want)
			}
		})
	}
	// A message of another chat is not pinnable here: message ids are
	// per-chat, so the id the private chat minted (its second message)
	// simply does not exist in the supergroup.
	sendUserMessage(t, s, 4242, 4242, "private one")
	other := sendUserMessage(t, s, 4242, 4242, "private two")
	code, body := s.call("pinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(other)}})
	if code != 400 || body["description"] != "Bad Request: message to pin not found" {
		t.Fatalf("pin of another chat's message: %d %v", code, body)
	}
	// A deleted message is not pinnable.
	s.call("deleteMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(msgID)}})
	code, body = s.call("pinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(msgID)}})
	if code != 400 || body["description"] != "Bad Request: message to pin not found" {
		t.Fatalf("pin of deleted message: %d %v", code, body)
	}
}

func TestPinChannelRights(t *testing.T) {
	for _, tc := range []struct {
		name   string
		member map[string]any
		ok     bool
		want   string
	}{
		{"administrator with can_edit_messages", map[string]any{"status": "administrator", "can_edit_messages": true}, true, ""},
		{"administrator with can_pin_messages only", map[string]any{"status": "administrator", "can_pin_messages": true}, false, "Bad Request: not enough rights to manage pinned messages in the chat"},
		{"creator", map[string]any{"status": "creator"}, true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStand(t, Options{BotID: 7001})
			member := tc.member
			member["user"] = map[string]any{"id": int64(7001), "is_bot": true, "first_name": "tgfake"}
			err := s.fake.ConfigureChat(ChatConfiguration{
				Chat:    botapi.ChatFullInfo{"id": int64(-200), "type": "channel", "title": "chan"},
				Members: []botapi.ChatMember{member},
			})
			if err != nil {
				t.Fatal(err)
			}
			// The bot posts into the channel itself, then pins its post.
			code, sent := s.call("sendMessage", url.Values{"chat_id": {"-200"}, "text": {"post"}})
			if code != 200 {
				t.Fatalf("sendMessage: %d %v", code, sent)
			}
			msgID := int(result(t, sent)["message_id"].(float64))
			code, body := s.call("pinChatMessage", url.Values{"chat_id": {"-200"}, "message_id": {fmt.Sprint(msgID)}})
			if tc.ok {
				if code != 200 || body["result"] != true {
					t.Fatalf("pin: %d %v", code, body)
				}
			} else if code != 400 || body["description"] != tc.want {
				t.Fatalf("pin: %d %v, want %q", code, body, tc.want)
			}
		})
	}
}

func TestPinPrivateChatNeedsNoRights(t *testing.T) {
	s := newStand(t, Options{BotID: 7001})
	msgID := sendUserMessage(t, s, 4242, 4242, "hello")
	code, body := s.call("pinChatMessage", url.Values{"chat_id": {"4242"}, "message_id": {fmt.Sprint(msgID)}})
	if code != 200 || body["result"] != true {
		t.Fatalf("pin in private chat: %d %v", code, body)
	}
	if pinned := pinnedOf(t, s, "4242"); pinned == nil {
		t.Fatal("private chat pinned_message missing")
	}
}

func TestMultiplePinsAndUnpin(t *testing.T) {
	s := pinStand(t, nil)
	first := sendUserMessage(t, s, -100, 42, "first")
	second := sendUserMessage(t, s, -100, 42, "second")
	s.call("pinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(first)}})
	s.call("pinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(second)}})
	if pinned := pinnedOf(t, s, "-100"); int(pinned["message_id"].(float64)) != second {
		t.Fatalf("most recent pin should win: %#v", pinned)
	}
	// unpinChatMessage without message_id unpins the most recent one.
	code, body := s.call("unpinChatMessage", url.Values{"chat_id": {"-100"}})
	if code != 200 || body["result"] != true {
		t.Fatalf("unpin: %d %v", code, body)
	}
	if pinned := pinnedOf(t, s, "-100"); pinned == nil || int(pinned["message_id"].(float64)) != first {
		t.Fatalf("after unpin the older pin should surface: %#v", pinned)
	}
	// unpinChatMessage with message_id unpins that one.
	code, body = s.call("unpinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(first)}})
	if code != 200 || body["result"] != true {
		t.Fatalf("unpin by id: %d %v", code, body)
	}
	if pinned := pinnedOf(t, s, "-100"); pinned != nil {
		t.Fatalf("no pin should remain: %#v", pinned)
	}
}

func TestUnpinNothingPinned(t *testing.T) {
	s := pinStand(t, nil)
	code, body := s.call("unpinChatMessage", url.Values{"chat_id": {"-100"}})
	if code != 400 || body["description"] != "Bad Request: Message to unpin not found" {
		t.Fatalf("unpin with nothing pinned: %d %v", code, body)
	}
	// unpinAllChatMessages is a no-op success on an empty pin list.
	code, body = s.call("unpinAllChatMessages", url.Values{"chat_id": {"-100"}})
	if code != 200 || body["result"] != true {
		t.Fatalf("unpinAll: %d %v", code, body)
	}
}

func TestUnpinNotPinnedMessageIsNoOp(t *testing.T) {
	s := pinStand(t, nil)
	msgID := sendUserMessage(t, s, -100, 42, "hi")
	code, body := s.call("unpinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(msgID)}})
	if code != 200 || body["result"] != true {
		t.Fatalf("unpin of an unpinned message should be a no-op success: %d %v", code, body)
	}
	code, body = s.call("unpinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {"999"}})
	if code != 400 || body["description"] != "Bad Request: message to unpin not found" {
		t.Fatalf("unpin of a missing message: %d %v", code, body)
	}
}

func TestUnpinAllClearsPins(t *testing.T) {
	s := pinStand(t, nil)
	for _, text := range []string{"a", "b"} {
		id := sendUserMessage(t, s, -100, 42, text)
		s.call("pinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(id)}})
	}
	code, body := s.call("unpinAllChatMessages", url.Values{"chat_id": {"-100"}})
	if code != 200 || body["result"] != true {
		t.Fatalf("unpinAll: %d %v", code, body)
	}
	if pinned := pinnedOf(t, s, "-100"); pinned != nil {
		t.Fatalf("pins should be cleared: %#v", pinned)
	}
}

func TestDeletingPinnedMessageUnpinsIt(t *testing.T) {
	s := pinStand(t, nil)
	keep := sendUserMessage(t, s, -100, 42, "keep")
	doomed := sendUserMessage(t, s, -100, 42, "doomed")
	s.call("pinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(keep)}})
	s.call("pinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(doomed)}})
	s.call("deleteMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(doomed)}})
	if pinned := pinnedOf(t, s, "-100"); pinned == nil || int(pinned["message_id"].(float64)) != keep {
		t.Fatalf("deleting a pinned message should remove it from pins: %#v", pinned)
	}
	s.call("deleteMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(keep)}})
	if pinned := pinnedOf(t, s, "-100"); pinned != nil {
		t.Fatalf("no pins should remain: %#v", pinned)
	}
}

func TestConfiguredPinnedMessageInteraction(t *testing.T) {
	s := pinStand(t, nil)
	// A configured pinned_message shows until the live pin state takes over.
	if err := s.fake.ConfigureChat(ChatConfiguration{
		Chat:    botapi.ChatFullInfo{"id": int64(-100), "type": "supergroup", "title": "pins", "pinned_message": map[string]any{"message_id": json.Number("555"), "text": "configured"}},
		Members: []botapi.ChatMember{{"status": "administrator", "user": map[string]any{"id": int64(7001), "is_bot": true, "first_name": "tgfake"}, "can_pin_messages": true}},
	}); err != nil {
		t.Fatal(err)
	}
	if pinned := pinnedOf(t, s, "-100"); pinned == nil || pinned["text"] != "configured" {
		t.Fatalf("configured pinned_message should show: %#v", pinned)
	}
	// A live pin overrides the configured one.
	msgID := sendUserMessage(t, s, -100, 42, "live")
	s.call("pinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(msgID)}})
	if pinned := pinnedOf(t, s, "-100"); pinned == nil || pinned["text"] != "live" {
		t.Fatalf("live pin should override configured: %#v", pinned)
	}
	// Once live pin state exists, unpinning everything clears pinned_message
	// instead of falling back to the configured one.
	s.call("unpinAllChatMessages", url.Values{"chat_id": {"-100"}})
	if pinned := pinnedOf(t, s, "-100"); pinned != nil {
		t.Fatalf("pinned_message should be gone: %#v", pinned)
	}
}
