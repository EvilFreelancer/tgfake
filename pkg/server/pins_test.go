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
		Chat: botapi.ChatFullInfo{"id": int64(-100), "type": "supergroup", "title": "pins", "username": "publicpins"},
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

// Client.cpp:9345-9348,9379-9404,9624-9642: Write access precedes lookup.
// MessagesManager.cpp:30418-30428,23127-23140: both methods then check rights
// (DialogManager.cpp:2973-3007) before rejecting service content.
func TestPinRightsRefusals(t *testing.T) {
	for _, method := range []string{"pin", "unpin"} {
		missing := "Bad Request: message to " + method + " not found"
		rights := "Bad Request: not enough rights to manage pinned messages in the chat"
		for _, tc := range []struct {
			status string
			target string
			code   int
			want   string
		}{
			{"left", "missing", 403, "Forbidden: bot is not a member of the supergroup chat"},
			{"kicked", "service", 403, "Forbidden: bot was kicked from the supergroup chat"},
			{"restricted", "normal", 403, "Forbidden: bot is not a member of the supergroup chat"},
			{"member", "normal", 400, rights}, {"administrator", "service", 400, rights},
			{"member", "missing", 400, missing}, {"creator", "service", 400, "Bad Request: service messages can't be pinned"},
		} {
			t.Run(method+"/"+tc.status+"/"+tc.target, func(t *testing.T) {
				s := pinStand(t, map[string]any{"status": tc.status, "is_member": false})
				id := 999
				switch tc.target {
				case "normal":
					id = sendUserMessage(t, s, -100, 42, "hi")
				case "service":
					_, service, err := s.fake.InjectMemberLifecycle(MemberLifecycle{ChatID: -100, Action: "join", User: botapi.User{ID: 99, FirstName: "new"}})
					if err != nil {
						t.Fatal(err)
					}
					id = service
				}
				code, body := s.call(method+"ChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(id)}})
				if code != tc.code || body["description"] != tc.want {
					t.Fatalf("got %d %v; want %d %q", code, body, tc.code, tc.want)
				}
			})
		}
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

// Client.cpp:8196 uses "Message", but 199-205 lowercases it on the wire.
func TestUnpinNothingPinned(t *testing.T) {
	s := pinStand(t, nil)
	code, body := s.call("unpinChatMessage", url.Values{"chat_id": {"-100"}})
	if code != 400 || body["description"] != "Bad Request: message to unpin not found" {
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

func TestPinServiceRegression(t *testing.T) {
	s := pinStand(t, nil)
	id := sendUserMessage(t, s, -100, 42, "hello")
	s.call("pinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(id)}})
	service := s.fake.Chat(-100).Messages[1].MessageID
	for _, method := range []string{"editMessageText", "editMessageReplyMarkup"} {
		code, body := s.call(method, url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(service)}, "text": {"changed"}, "reply_markup": {`{"inline_keyboard":[]}`}})
		if code != 400 || body["description"] != "Bad Request: message can't be edited" {
			t.Errorf("%s: %d %v", method, code, body)
		}
	}
	before := s.fake.PendingUpdates()
	code, body := s.sim("POST", "/sim/message/edit", IncomingMessageEdit{ChatID: -100, MessageID: service, Text: "changed"})
	if code != 400 || body["error"] != "Bad Request: message can't be edited" || s.fake.PendingUpdates() != before {
		t.Errorf("simulation edit: %d %v, pending %d (was %d)", code, body, s.fake.PendingUpdates(), before)
	}
	v := s.fake.Chat(-100).Messages[1]
	if v.PinnedMessageID != id || v.Text != "" || v.Edited {
		t.Errorf("service changed: %+v", v)
	}
	_, svc, err := s.fake.InjectMemberLifecycle(MemberLifecycle{ChatID: -100, Action: "join", User: botapi.User{ID: 99, FirstName: "new"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, mid := range []int{service, svc} {
		code, body := s.call("pinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(mid)}})
		if code != 400 || body["description"] != "Bad Request: service messages can't be pinned" {
			t.Errorf("pin service: %d %v", code, body)
		}
	}
}

func TestConfiguredPinUnpinRegression(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		t.Run(fmt.Sprint(explicit), func(t *testing.T) {
			s := pinStand(t, nil)
			id := sendUserMessage(t, s, -100, 42, "fixture")
			if err := s.fake.ConfigureChat(ChatConfiguration{Chat: botapi.ChatFullInfo{"id": int64(-100), "type": "supergroup", "pinned_message": map[string]any{"message_id": id, "text": "fixture"}}, Members: []botapi.ChatMember{{"status": "creator", "user": map[string]any{"id": int64(7001)}}}}); err != nil {
				t.Fatal(err)
			}
			p := url.Values{"chat_id": {"-100"}}
			if explicit {
				p.Set("message_id", fmt.Sprint(id))
			}
			code, body := s.call("unpinChatMessage", p)
			if code != 200 || body["result"] != true {
				t.Fatalf("unpin: %d %v", code, body)
			}
			if pinned := pinnedOf(t, s, "-100"); pinned != nil {
				t.Fatalf("still pinned: %v", pinned)
			}
		})
	}
}

func TestPinReverseOrderRegression(t *testing.T) {
	s := pinStand(t, nil)
	a := sendUserMessage(t, s, -100, 42, "a")
	b := sendUserMessage(t, s, -100, 42, "b")
	for _, id := range []int{b, a} {
		s.call("pinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(id)}})
	}
	if p := pinnedOf(t, s, "-100"); p == nil || p["message_id"] != float64(b) {
		t.Fatalf("most recent: %v", p)
	}
	code, body := s.call("unpinChatMessage", url.Values{"chat_id": {"-100"}})
	if code != 200 {
		t.Fatal(code, body)
	}
	if p := pinnedOf(t, s, "-100"); p == nil || p["message_id"] != float64(a) {
		t.Fatalf("remaining: %v", p)
	}
}

func TestConfiguredPinDeletionRegression(t *testing.T) {
	s := pinStand(t, nil)
	a := sendUserMessage(t, s, -100, 42, "a")
	b := sendUserMessage(t, s, -100, 42, "b")
	if err := s.fake.ConfigureChat(ChatConfiguration{Chat: botapi.ChatFullInfo{"id": int64(-100), "type": "supergroup", "description": "keep", "pinned_message": map[string]any{"message_id": a, "text": "a"}}}); err != nil {
		t.Fatal(err)
	}
	s.call("deleteMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(b)}})
	if pinnedOf(t, s, "-100") == nil {
		t.Fatal("unrelated delete cleared pin")
	}
	s.call("deleteMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(a)}})
	code, body := s.call("getChat", url.Values{"chat_id": {"-100"}})
	info := result(t, body)
	if code != 200 || info["pinned_message"] != nil || info["description"] != "keep" {
		t.Fatalf("chat: %d %v", code, body)
	}
	// Deleting the configured pin marks live pin state, so reconfiguring the
	// chat with the same fixture must not resurrect the deleted pin: live pin
	// state wins over a configured pinned_message the way ChatFullInfo carries
	// the pin the chat actually has.
	if err := s.fake.ConfigureChat(ChatConfiguration{Chat: botapi.ChatFullInfo{"id": int64(-100), "type": "supergroup", "description": "keep", "pinned_message": map[string]any{"message_id": a, "text": "a"}}}); err != nil {
		t.Fatal(err)
	}
	code, body = s.call("getChat", url.Values{"chat_id": {"-100"}})
	info = result(t, body)
	if code != 200 || info["pinned_message"] != nil || info["description"] != "keep" {
		t.Fatalf("reconfiguration resurrected the deleted pin: %d %v", code, body)
	}
}

// A configured pinned_message of a basic group names a message id in the old
// chat's id space. MigrateChat mints a fresh supergroup whose first message is
// the migrate_from_chat_id service message, so carrying the fixture pin into
// the new id space makes getChat advertise a pin that resolves to that service
// message and can never be removed. The Bot API treats the upgraded chat as a
// new supergroup with its own message ids, and the stand already documents that
// the old transcript and its live pins are not copied, so the new supergroup
// starts unpinned. The service-message refusal must stay intact.
func TestConfiguredPinMigrationUnpinRegression(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		t.Run(fmt.Sprint(explicit), func(t *testing.T) {
			s := newStand(t, Options{BotID: 7001})
			if err := s.fake.ConfigureChat(ChatConfiguration{Chat: botapi.ChatFullInfo{"id": int64(-10), "type": "group", "pinned_message": map[string]any{"message_id": 1, "text": "fixture"}}, Members: []botapi.ChatMember{{"status": "creator", "user": map[string]any{"id": int64(7001)}}}}); err != nil {
				t.Fatal(err)
			}
			if _, _, err := s.fake.MigrateChat(ChatMigration{ChatID: -10, NewChatID: -20}); err != nil {
				t.Fatal(err)
			}
			// The fixture pin is not carried into the new id space.
			if p := pinnedOf(t, s, "-20"); p != nil {
				t.Fatalf("migration carried the old fixture pin: %v", p)
			}
			// Message 1 of the new supergroup is the migrate_from_chat_id
			// service message; unpinning it by id keeps Telegram's refusal.
			p := url.Values{"chat_id": {"-20"}}
			if explicit {
				p.Set("message_id", "1")
			}
			code, body := s.call("unpinChatMessage", p)
			if explicit {
				if code != 400 || body["description"] != "Bad Request: service messages can't be pinned" {
					t.Fatalf("explicit unpin of the migration service message: %d %v", code, body)
				}
				return
			}
			// The omitted path no longer falls back to the service message:
			// nothing is pinned, so Telegram's not-found refusal applies.
			if code != 400 || body["description"] != "Bad Request: message to unpin not found" {
				t.Fatalf("omitted unpin after migration: %d %v", code, body)
			}
		})
	}
}

func TestConfiguredPinMigrationRegression(t *testing.T) {
	s := newStand(t, Options{BotID: 7001})
	if err := s.fake.ConfigureChat(ChatConfiguration{Chat: botapi.ChatFullInfo{"id": int64(-10), "type": "group", "pinned_message": map[string]any{"message_id": 123}}, Members: []botapi.ChatMember{{"status": "creator", "user": map[string]any{"id": int64(7001)}}}}); err != nil {
		t.Fatal(err)
	}
	code, body := s.call("unpinAllChatMessages", url.Values{"chat_id": {"-10"}})
	if code != 200 {
		t.Fatal(code, body)
	}
	if _, _, err := s.fake.MigrateChat(ChatMigration{ChatID: -10, NewChatID: -20}); err != nil {
		t.Fatal(err)
	}
	if p := pinnedOf(t, s, "-20"); p != nil {
		t.Fatalf("resurrected pin: %v", p)
	}
}

func TestChannelPinUpdateSubscriptionRegression(t *testing.T) {
	for _, kind := range []string{"message", "channel_post"} {
		t.Run(kind, func(t *testing.T) {
			s := newStand(t, Options{BotID: 7001, AllowedUpdates: []string{kind}})
			if err := s.fake.ConfigureChat(ChatConfiguration{Chat: botapi.ChatFullInfo{"id": int64(-200), "type": "channel"}, Members: []botapi.ChatMember{{"status": "creator", "user": map[string]any{"id": int64(7001)}}}}); err != nil {
				t.Fatal(err)
			}
			_, body := s.call("sendMessage", url.Values{"chat_id": {"-200"}, "text": {"post"}})
			id := int(result(t, body)["message_id"].(float64))
			code, body := s.call("pinChatMessage", url.Values{"chat_id": {"-200"}, "message_id": {fmt.Sprint(id)}})
			if code != 200 {
				t.Fatal(code, body)
			}
			_, body = s.call("getUpdates", nil)
			batch := updates(t, body)
			if kind == "message" {
				if len(batch) != 0 {
					t.Fatalf("unexpected updates: %v", batch)
				}
				return
			}
			if len(batch) != 1 {
				t.Fatalf("updates: %v", batch)
			}
			// Client.cpp:20500-20515,5066-5072: channel sender without a user.
			post, ok := batch[0]["channel_post"].(map[string]any)
			sender, _ := post["sender_chat"].(map[string]any)
			if !ok || sender["id"] != float64(-200) || sender["type"] != "channel" || post["from"] != nil || post["pinned_message"] == nil || batch[0]["message"] != nil {
				t.Fatalf("channel post: %v", batch)
			}
		})
	}
}

func TestConfiguredPinUnpinWithoutStoredMessage(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		t.Run(fmt.Sprint(explicit), func(t *testing.T) {
			s := pinStand(t, nil)
			if err := s.fake.ConfigureChat(ChatConfiguration{Chat: botapi.ChatFullInfo{"id": int64(-100), "type": "supergroup", "pinned_message": map[string]any{"message_id": 555}}, Members: []botapi.ChatMember{{"status": "creator", "user": map[string]any{"id": int64(7001)}}}}); err != nil {
				t.Fatal(err)
			}
			other := sendUserMessage(t, s, -100, 42, "other")
			code, body := s.call("unpinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(other)}})
			if code != 200 {
				t.Fatal(code, body)
			}
			if pinnedOf(t, s, "-100") == nil {
				t.Fatal("unrelated unpin cleared configured pin")
			}
			p := url.Values{"chat_id": {"-100"}}
			if explicit {
				p.Set("message_id", "555")
			}
			code, body = s.call("unpinChatMessage", p)
			if code != 200 || body["result"] != true {
				t.Fatal(code, body)
			}
			if pinnedOf(t, s, "-100") != nil {
				t.Fatal("configured pin remains")
			}
		})
	}
}

func TestPinServiceMessageCannotBeRelayed(t *testing.T) {
	for _, tc := range []struct {
		method      string
		description string
	}{
		{"copyMessage", "Bad Request: the message can't be copied"},
		{"forwardMessage", "Bad Request: the message can't be forwarded"},
	} {
		t.Run(tc.method, func(t *testing.T) {
			s := pinStand(t, nil)
			id := sendUserMessage(t, s, -100, 42, "important")
			s.call("pinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(id)}})
			service := s.fake.Chat(-100).Messages[1].MessageID
			code, body := s.call(tc.method, url.Values{"chat_id": {"-200"}, "from_chat_id": {"-100"}, "message_id": {fmt.Sprint(service)}})
			if code != 400 || body["description"] != tc.description {
				t.Fatalf("single relay: %d %v", code, body)
			}
			if messages := s.fake.Chat(-200).Messages; len(messages) != 0 {
				t.Fatalf("relay created messages: %#v", messages)
			}
		})
	}
	for _, method := range []string{"copyMessages", "forwardMessages"} {
		t.Run(method, func(t *testing.T) {
			s := pinStand(t, nil)
			id := sendUserMessage(t, s, -100, 42, "important")
			s.call("pinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {fmt.Sprint(id)}})
			service := s.fake.Chat(-100).Messages[1].MessageID
			// Client.cpp:7918-7930 skips missing ids before TDLib (MessagesManager.cpp:24649-24650).
			// Existing but unforwardable messages return null slots instead (Client.cpp:7403-7409).
			for _, tc := range []struct{ ids, want string }{
				{"[999]", "Bad Request: there are no messages to forward"},
				{fmt.Sprintf("[%d]", service), "Bad Request: messages can't be forwarded"},
				{fmt.Sprintf("[%d,999]", service), "Bad Request: messages can't be forwarded"},
			} {
				code, body := s.call(method, url.Values{"chat_id": {"-200"}, "from_chat_id": {"-100"}, "message_ids": {tc.ids}})
				if code != 400 || body["description"] != tc.want {
					t.Errorf("%s: %d %v, want %q", tc.ids, code, body, tc.want)
				}
			}
			code, body := s.call(method, url.Values{"chat_id": {"-200"}, "from_chat_id": {"-100"}, "message_ids": {fmt.Sprintf("[%d,%d]", id, service)}})
			if code != 200 {
				t.Fatalf("bulk relay: %d %v", code, body)
			}
			messages := s.fake.Chat(-200).Messages
			if len(messages) != 1 || messages[0].PinnedMessageID != 0 || messages[0].Text != "important" {
				t.Fatalf("bulk relay messages: %#v", messages)
			}
		})
	}
}

func TestConfiguredRepinAndMalformedUnpin(t *testing.T) {
	s := newStand(t, Options{})
	id := sendUserMessage(t, s, 42, 42, "stored")
	if err := s.fake.ConfigureChat(ChatConfiguration{Chat: botapi.ChatFullInfo{"id": 42, "type": "private", "pinned_message": map[string]any{"message_id": id, "text": "configured"}}}); err != nil {
		t.Fatal(err)
	}
	before := s.fake.PendingUpdates()
	code, body := s.call("pinChatMessage", url.Values{"chat_id": {"42"}, "message_id": {fmt.Sprint(id)}})
	if code != 200 || body["result"] != true || s.fake.PendingUpdates() != before || len(s.fake.Chat(42).Messages) != 1 || pinnedOf(t, s, "42")["text"] != "configured" {
		t.Errorf("fixture re-pin: %d %v, transcript: %v", code, body, s.fake.Chat(42).Messages)
	}
	// Client.cpp:14089-14099,16861-16865: a nonnumeric ID selects the last pin.
	code, body = s.call("unpinChatMessage", url.Values{"chat_id": {"42"}, "message_id": {"abc"}})
	if code != 200 || body["result"] != true || pinnedOf(t, s, "42") != nil {
		t.Fatalf("malformed unpin: %d %v", code, body)
	}
}

func TestPinExpiredMembership(t *testing.T) {
	for _, status := range []string{"restricted", "kicked"} {
		for _, readFirst := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/getChatFirst=%t", status, readFirst), func(t *testing.T) {
				s := pinStand(t, map[string]any{"status": status, "is_member": false, "until_date": 1})
				if readFirst {
					pinnedOf(t, s, "-100")
				}
				code, body := s.call("pinChatMessage", url.Values{"chat_id": {"-100"}, "message_id": {"999"}})
				if code != 403 || body["description"] != "Forbidden: bot is not a member of the supergroup chat" {
					t.Fatal(code, body)
				}
			})
		}
	}
}

func TestPinFixtureOnlyRepin(t *testing.T) {
	s := newStand(t, Options{})
	if err := s.fake.ConfigureChat(ChatConfiguration{Chat: botapi.ChatFullInfo{"id": 42, "type": "private", "pinned_message": map[string]any{"message_id": 555, "text": "fixture"}}}); err != nil {
		t.Fatal(err)
	}
	code, body := s.call("pinChatMessage", url.Values{"chat_id": {"42"}, "message_id": {"555"}})
	if code != 200 || body["result"] != true {
		t.Fatal(code, body)
	}
	if pin := pinnedOf(t, s, "42"); pin["message_id"] != float64(555) || pin["text"] != "fixture" {
		t.Fatal(pin)
	}
	if len(s.fake.Chat(42).Messages) != 0 || s.fake.PendingUpdates() != 0 {
		t.Fatal("fixture re-pin generated a message or update")
	}
}

func TestPinUnpinIDPrefix(t *testing.T) {
	for input, want := range map[string]int{"1x": 2, "abc": 1} {
		t.Run(input, func(t *testing.T) {
			s := newStand(t, Options{})
			first := sendUserMessage(t, s, 42, 42, "first")
			second := sendUserMessage(t, s, 42, 42, "second")
			for _, id := range []int{first, second} {
				code, body := s.call("pinChatMessage", url.Values{"chat_id": {"42"}, "message_id": {fmt.Sprint(id)}})
				if code != 200 {
					t.Fatal(code, body)
				}
			}
			code, body := s.call("unpinChatMessage", url.Values{"chat_id": {"42"}, "message_id": {input}})
			if code != 200 || body["result"] != true {
				t.Fatal(code, body)
			}
			if pin := pinnedOf(t, s, "42"); pin["message_id"] != float64(want) {
				t.Fatalf("want remaining pin %d, got %v", want, pin)
			}
			s.call("unpinChatMessage", url.Values{"chat_id": {"42"}})
			if pin := pinnedOf(t, s, "42"); pin != nil {
				t.Fatalf("unexpected extra pin %v", pin)
			}
		})
	}
}

func TestPinGetChatOmitsNestedReply(t *testing.T) {
	s := newStand(t, Options{})
	id := sendUserMessage(t, s, 42, 42, "original")
	_, body := s.call("sendMessage", url.Values{"chat_id": {"42"}, "text": {"reply"}, "reply_parameters": {fmt.Sprintf(`{"message_id":%d}`, id)}})
	reply := result(t, body)
	if reply["reply_to_message"] == nil {
		t.Fatal(reply)
	}
	code, body := s.call("pinChatMessage", url.Values{"chat_id": {"42"}, "message_id": {fmt.Sprint(reply["message_id"])}})
	if code != 200 {
		t.Fatal(code, body)
	}
	pin := pinnedOf(t, s, "42")
	if _, ok := pin["reply_to_message"]; ok || pin["message_id"] != reply["message_id"] {
		t.Fatal(pin)
	}
}

func TestPinServiceReplyAfterDeletion(t *testing.T) {
	s := newStand(t, Options{})
	id := sendUserMessage(t, s, 42, 42, "old")
	for _, method := range []string{"pinChatMessage", "deleteMessage"} {
		code, body := s.call(method, url.Values{"chat_id": {"42"}, "message_id": {fmt.Sprint(id)}})
		if code != 200 {
			t.Fatal(method, code, body)
		}
	}
	_, body := s.call("sendMessage", url.Values{"chat_id": {"42"}, "text": {"reply"}, "reply_parameters": {`{"message_id":2}`}})
	reply, _ := result(t, body)["reply_to_message"].(map[string]any)
	if _, hasPin := reply["pinned_message"]; hasPin || reply["message_id"] != float64(2) {
		t.Errorf("new reply quote: %v", reply)
	}
	_, body = s.call("getUpdates", nil)
	batch := updates(t, body)
	if len(batch) != 2 {
		t.Fatal(batch)
	}
	svc, _ := batch[1]["message"].(map[string]any)
	pin, _ := svc["pinned_message"].(map[string]any)
	if svc["message_id"] != float64(2) || pin["text"] != "old" {
		t.Fatalf("queued pin update: %v", svc)
	}
}

func TestPinMethodsByUsername(t *testing.T) {
	for _, method := range []string{"pinChatMessage", "unpinChatMessage", "unpinAllChatMessages"} {
		t.Run(method, func(t *testing.T) {
			s := pinStand(t, nil)
			id := sendUserMessage(t, s, -100, 42, "target")
			p := url.Values{"message_id": {fmt.Sprint(id)}}
			if method != "pinChatMessage" {
				p.Set("chat_id", "-100")
				if code, b := s.call("pinChatMessage", p); code != 200 {
					t.Fatal(code, b)
				}
			}
			for ref, want := range map[string]string{"@unknown": "Bad Request: chat not found", "@": "Bad Request: chat not found", "": "Bad Request: chat_id is empty"} {
				p.Set("chat_id", ref)
				if code, b := s.call(method, p); code != 400 || b["description"] != want {
					t.Errorf("%q: %d %v; want %q", ref, code, b, want)
				}
			}
			p.Set("chat_id", "@PublicPins")
			if code, b := s.call(method, p); code != 200 || b["result"] != true {
				t.Fatal(code, b)
			}
			if pin := pinnedOf(t, s, "-100"); (pin != nil) != (method == "pinChatMessage") {
				t.Fatalf("unexpected pin: %v", pin)
			}
		})
	}
}

func TestPinMigratedUsername(t *testing.T) {
	s := newStand(t, Options{BotID: 7001})
	if err := s.fake.ConfigureChat(ChatConfiguration{Chat: botapi.ChatFullInfo{"id": int64(-10), "type": "group", "username": "publicpins"}, Members: []botapi.ChatMember{{"status": "creator", "user": map[string]any{"id": int64(7001)}}}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.fake.MigrateChat(ChatMigration{ChatID: -10, NewChatID: -100}); err != nil {
		t.Fatal(err)
	}
	s.fake.mu.Lock()
	oldName := s.fake.chats[-10].info["username"]
	s.fake.mu.Unlock()
	if oldName == "publicpins" {
		t.Error("old group retained the public username")
	}
	id := sendUserMessage(t, s, -100, 42, "new chat only")
	p := url.Values{"chat_id": {"@PublicPins"}, "message_id": {fmt.Sprint(id)}}
	for range 2 {
		for _, method := range []string{"pinChatMessage", "unpinChatMessage", "pinChatMessage", "unpinAllChatMessages"} {
			if code, b := s.call(method, p); code != 200 || b["result"] != true {
				t.Fatalf("%s: %d %v", method, code, b)
			}
			if pin := pinnedOf(t, s, "-100"); (pin != nil) != (method == "pinChatMessage") {
				t.Fatalf("%s: unexpected new supergroup pin %v", method, pin)
			}
		}
	}
	for _, ref := range []string{"-10", "-10tail", " -10 "} {
		p.Set("chat_id", ref)
		code, b := s.call("pinChatMessage", p)
		params, _ := b["parameters"].(map[string]any)
		if ref == " -10 " {
			if code != 400 || b["description"] != "Bad Request: chat not found" {
				t.Errorf("%q: %d %v", ref, code, b)
			}
			continue
		}
		if code != 400 || params["migrate_to_chat_id"] != float64(-100) {
			t.Errorf("%q: %d %v", ref, code, b)
		}
	}
}

// ConfigureChat replaces a chat's whole configured info, so reapplying a
// pre-migration fixture restores the username MigrateChat cleared from the
// source. The destination inherited that username at migration, so both chats
// carry it and a map scan would resolve @username to either one, making pin
// routing nondeterministic. The username belongs to the upgraded chat: a
// recorded migration source never answers to it, while its numeric use keeps
// answering with the migrate error.
func TestPinMigratedUsernameAfterSourceReconfigured(t *testing.T) {
	s := newStand(t, Options{BotID: 7001})
	oldFixture := ChatConfiguration{
		Chat:    botapi.ChatFullInfo{"id": int64(-10), "type": "group", "title": "Legacy", "username": "publicpins"},
		Members: []botapi.ChatMember{{"status": "creator", "user": map[string]any{"id": int64(7001)}}},
	}
	if err := s.fake.ConfigureChat(oldFixture); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.fake.MigrateChat(ChatMigration{ChatID: -10, NewChatID: -100}); err != nil {
		t.Fatal(err)
	}
	// Reapplying the pre-migration fixture restores the username on the source.
	if err := s.fake.ConfigureChat(oldFixture); err != nil {
		t.Fatal(err)
	}
	id := sendUserMessage(t, s, -100, 42, "new chat only")
	// Every username call routes to the destination, never to the source.
	for range 3 {
		for _, method := range []string{"pinChatMessage", "unpinChatMessage", "pinChatMessage", "unpinAllChatMessages"} {
			p := url.Values{"chat_id": {"@PublicPins"}, "message_id": {fmt.Sprint(id)}}
			if code, b := s.call(method, p); code != 200 || b["result"] != true {
				t.Fatalf("%s: %d %v", method, code, b)
			}
			if pin := pinnedOf(t, s, "-100"); (pin != nil) != (method == "pinChatMessage") {
				t.Fatalf("%s: unexpected new supergroup pin %v", method, pin)
			}
		}
	}
	// getChat by username resolves to the destination too.
	code, body := s.call("getChat", url.Values{"chat_id": {"@PublicPins"}})
	if code != 200 || result(t, body)["id"] != float64(-100) {
		t.Fatalf("getChat @PublicPins: %d %v", code, body)
	}
	// Numeric use of the source still answers with the migrate error.
	for _, ref := range []string{"-10", "-10tail"} {
		p := url.Values{"chat_id": {ref}, "message_id": {fmt.Sprint(id)}}
		code, b := s.call("pinChatMessage", p)
		params, _ := b["parameters"].(map[string]any)
		if code != 400 || params["migrate_to_chat_id"] != float64(-100) {
			t.Errorf("%q: %d %v", ref, code, b)
		}
	}
}

func TestPinNumericChatID(t *testing.T) {
	for _, method := range []string{"pinChatMessage", "unpinChatMessage", "unpinAllChatMessages"} {
		t.Run(method, func(t *testing.T) {
			s := pinStand(t, nil)
			id := sendUserMessage(t, s, -100, 42, "target")
			p := url.Values{"message_id": {fmt.Sprint(id)}, "chat_id": {"-100"}}
			if method != "pinChatMessage" {
				if code, b := s.call("pinChatMessage", p); code != 200 {
					t.Fatal(code, b)
				}
			}
			for _, ref := range []string{"absent", "", "0", "abc", " -100 ", "+0"} {
				p.Set("chat_id", ref)
				want := "Bad Request: chat not found"
				if ref == "absent" {
					p.Del("chat_id")
				}
				if p.Get("chat_id") == "" {
					want = "Bad Request: chat_id is empty"
				}
				if code, b := s.call(method, p); code != 400 || b["description"] != want {
					t.Errorf("%q: %d %v, want 400 %q", ref, code, b, want)
				}
				if pin := pinnedOf(t, s, "-100"); (pin != nil) != (method != "pinChatMessage") {
					t.Errorf("%q changed pin: %v", ref, pin)
				}
			}
			p.Set("chat_id", "-100tail")
			if code, b := s.call(method, p); code != 200 || b["result"] != true {
				t.Fatal(code, b)
			}
			if pin := pinnedOf(t, s, "-100"); (pin != nil) != (method == "pinChatMessage") {
				t.Fatalf("unexpected pin: %v", pin)
			}
		})
	}
}
