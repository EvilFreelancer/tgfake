package server

import (
	"net/url"
	"strconv"
	"testing"

	"github.com/EvilFreelancer/tgfake/pkg/botapi"
)

func TestDiceValueOutsideTheEmojiRangeIsRefused(t *testing.T) {
	s := newStand(t, Options{})
	for _, tc := range []struct {
		emoji string
		value int
		want  string
	}{
		{"🎲", 7, "dice value of 🎲 must be from 1 to 6"},
		{"🎯", 7, "dice value of 🎯 must be from 1 to 6"},
		{"🎳", 7, "dice value of 🎳 must be from 1 to 6"},
		{"🏀", 6, "dice value of 🏀 must be from 1 to 5"},
		{"⚽", 6, "dice value of ⚽ must be from 1 to 5"},
		{"🎰", 65, "dice value of 🎰 must be from 1 to 64"},
		{"🎲", -1, "dice value of 🎲 must be from 1 to 6"},
	} {
		code, body := s.sim("POST", "/sim/message", map[string]any{"dice": map[string]any{"emoji": tc.emoji, "value": tc.value}})
		if code != 400 || body["error"] != tc.want {
			t.Fatalf("%s %d: %d %v, want 400 %q", tc.emoji, tc.value, code, body, tc.want)
		}
	}
	if pending := s.fake.Chat(4242).Messages; len(pending) != 0 {
		t.Fatalf("a refused throw reached the chat: %v", pending)
	}
}

func TestDiceExplicitZeroValueIsRefused(t *testing.T) {
	s := newStand(t, Options{})
	code, body := s.sim("POST", "/sim/message", map[string]any{"dice": map[string]any{"emoji": "🎲", "value": 0}})
	if code != 400 || body["error"] != "dice value of 🎲 must be from 1 to 6" {
		t.Fatalf("explicit zero: %d %v", code, body)
	}
	code, body = s.sim("POST", "/sim/message", map[string]any{"dice": map[string]any{"emoji": "🎲", "value": nil}})
	if code != 400 || body["error"] != "dice value must be an integer" {
		t.Fatalf("explicit null: %d %v", code, body)
	}
	code, body = s.sim("POST", "/sim/message", map[string]any{"dice": map[string]any{"emoji": "🎲"}})
	if code != 200 {
		t.Fatalf("omitted value: %d %v", code, body)
	}
}

func TestDiceAcceptsTheHighestValueOfEachEmoji(t *testing.T) {
	s := newStand(t, Options{})
	for emoji, faces := range map[string]int{"🎲": 6, "🎯": 6, "🎳": 6, "🏀": 5, "⚽": 5, "🎰": 64} {
		for _, value := range []int{1, faces} {
			code, body := s.sim("POST", "/sim/message", map[string]any{"dice": map[string]any{"emoji": emoji, "value": value}})
			dice, _ := body["dice"].(map[string]any)
			if code != 200 || dice["emoji"] != emoji || dice["value"] != float64(value) {
				t.Fatalf("%s %d: %d %v", emoji, value, code, body)
			}
		}
	}
}

func TestDiceEmojiOutsideTheSixIsRefused(t *testing.T) {
	s := newStand(t, Options{})
	for _, emoji := range []string{"🃏", "dice", "🎲🎲", "6", "️", "️🎲️️", "🎲️️"} {
		code, body := s.sim("POST", "/sim/message", map[string]any{"dice": map[string]any{"emoji": emoji, "value": 1}})
		if code != 400 || body["error"] != "dice emoji must be one of 🎲 🎯 🎳 🏀 ⚽ 🎰" {
			t.Fatalf("%q: %d %v", emoji, code, body)
		}
	}
}

func TestDiceDrawsAValueInTheEmojiRange(t *testing.T) {
	s := newStand(t, Options{})
	for emoji, faces := range map[string]int{"🎲": 6, "🎯": 6, "🎳": 6, "🏀": 5, "⚽": 5, "🎰": 64} {
		for i := 0; i < 50; i++ {
			code, body := s.sim("POST", "/sim/message", map[string]any{"dice": map[string]any{"emoji": emoji}})
			dice, _ := body["dice"].(map[string]any)
			value, _ := dice["value"].(float64)
			if code != 200 || value < 1 || value > float64(faces) {
				t.Fatalf("%s: %d %v, want a value from 1 to %d", emoji, code, body, faces)
			}
			messages := s.fake.Chat(4242).Messages
			if got := messages[len(messages)-1].Dice; got == nil || got.Emoji != emoji || float64(got.Value) != value {
				t.Fatalf("%s: the answer names %v, the chat holds %+v", emoji, value, got)
			}
		}
	}
}

func TestDiceWithoutAnEmojiThrowsTheDie(t *testing.T) {
	s := newStand(t, Options{})
	code, body := s.sim("POST", "/sim/message", map[string]any{"dice": map[string]any{"value": 3}})
	dice, _ := body["dice"].(map[string]any)
	if code != 200 || dice["emoji"] != "🎲" || dice["value"] != float64(3) {
		t.Fatalf("throw: %d %v", code, body)
	}
}

func TestDiceEmojiLosesItsVariationSelector(t *testing.T) {
	s := newStand(t, Options{})
	code, body := s.sim("POST", "/sim/message", map[string]any{"dice": map[string]any{"emoji": "⚽️", "value": 5}})
	if code != 200 {
		t.Fatalf("throw: %d %v", code, body)
	}
	got, _ := s.pollMessage()["dice"].(map[string]any)
	if got["emoji"] != "⚽" || got["value"] != float64(5) {
		t.Fatalf("dice = %v, want ⚽ without U+FE0F", got)
	}
	code, body = s.sim("POST", "/sim/message", map[string]any{"dice": map[string]any{"emoji": "⚽️", "value": 6}})
	if code != 400 || body["error"] != "dice value of ⚽ must be from 1 to 5" {
		t.Fatalf("out of range: %d %v", code, body)
	}
}

func TestDiceMessageCarriesNothingElse(t *testing.T) {
	s := newStand(t, Options{})
	dice := map[string]any{"emoji": "🎲", "value": 2}
	for name, body := range map[string]map[string]any{
		"text":     {"dice": dice, "text": "lucky"},
		"mention":  {"dice": dice, "mention": true},
		"entities": {"dice": dice, "entities": []map[string]any{{"type": "bold", "offset": 0, "length": 1}}},
		"sticker":  {"dice": dice, "sticker": map[string]any{"file_id": "s", "file_unique_id": "u", "type": "regular", "width": 512, "height": 512}},
	} {
		code, answer := s.sim("POST", "/sim/message", body)
		if code != 400 || answer["error"] != "a dice message has no text, mention, entities or sticker" {
			t.Fatalf("%s: %d %v", name, code, answer)
		}
	}
	code, answer := s.sim("POST", "/sim/message", map[string]any{"dice": dice})
	if code != 200 {
		t.Fatalf("throw: %d %v", code, answer)
	}
	msg := s.pollMessage()
	for _, field := range []string{"text", "entities", "sticker"} {
		if _, has := msg[field]; has {
			t.Fatalf("a dice message carries %s: %v", field, msg)
		}
	}
	view := s.fake.Chat(4242).Messages[0]
	if view.Text != "" || view.Dice == nil || *view.Dice != (botapi.Dice{Emoji: "🎲", Value: 2}) {
		t.Fatalf("transcript = %+v", view)
	}
}

func TestDiceTranscriptLine(t *testing.T) {
	s := newStand(t, Options{})
	s.sim("POST", "/sim/message", map[string]any{"text": "my turn"})
	s.sim("POST", "/sim/message", map[string]any{"dice": map[string]any{"emoji": "🏀", "value": 5}})
	if got, want := s.fake.Chat(4242).Text(), "[1] alice: my turn\n[2] alice: [dice 🏀 5]\n"; got != want {
		t.Fatalf("transcript = %q, want %q", got, want)
	}
	_, body := s.sim("GET", "/sim/chat/4242", nil)
	messages, _ := body["messages"].([]any)
	second, _ := messages[1].(map[string]any)
	dice, _ := second["dice"].(map[string]any)
	if dice["emoji"] != "🏀" || dice["value"] != float64(5) {
		t.Fatalf("JSON transcript message = %v", second)
	}
}

func TestDiceCannotBeEdited(t *testing.T) {
	s := newStand(t, Options{})
	_, answer := s.sim("POST", "/sim/message", map[string]any{"dice": map[string]any{"emoji": "🎯", "value": 6}})
	id := int(answer["message_id"].(float64))
	code, body := s.sim("POST", "/sim/message/edit", IncomingMessageEdit{ChatID: 4242, MessageID: id, Text: "6"})
	if code != 400 || body["error"] != "Bad Request: message can't be edited" {
		t.Fatalf("edit: %d %v", code, body)
	}
	s.fake.mu.Lock()
	pending := len(s.fake.pending)
	s.fake.mu.Unlock()
	if view := s.fake.Chat(4242).Messages[0]; pending != 1 || view.Edited || view.Text != "" {
		t.Fatalf("a refused edit changed the throw: %d pending, %+v", pending, view)
	}
}

func TestDiceIsNotMedia(t *testing.T) {
	s := newStand(t, Options{})
	code, body := s.sim("POST", "/sim/media", map[string]any{"type": "document", "data": "aGVsbG8=", "dice": map[string]any{"emoji": "🎲", "value": 1}})
	if code != 400 || body["error"] != "a media message carries no dice" {
		t.Fatalf("media: %d %v", code, body)
	}
}

func TestReplyToADiceQuotesTheThrow(t *testing.T) {
	s := newStand(t, Options{})
	_, answer := s.sim("POST", "/sim/message", map[string]any{"dice": map[string]any{"emoji": "🎳", "value": 6}})
	id := int(answer["message_id"].(float64))
	s.pollMessage()
	code, body := s.call("sendMessage", url.Values{"chat_id": {"4242"}, "text": {"strike!"}, "reply_parameters": {`{"message_id":` + strconv.Itoa(id) + `}`}})
	if code != 200 {
		t.Fatalf("sendMessage: %d %v", code, body)
	}
	quoted, _ := result(t, body)["reply_to_message"].(map[string]any)
	dice, _ := quoted["dice"].(map[string]any)
	if dice["emoji"] != "🎳" || dice["value"] != float64(6) {
		t.Fatalf("reply_to_message = %v", quoted)
	}
}

func TestBotForwardKeepsTheThrow(t *testing.T) {
	s := newStand(t, Options{})
	_, answer := s.sim("POST", "/sim/message", map[string]any{"dice": map[string]any{"emoji": "🎰", "value": 64}})
	id := int(answer["message_id"].(float64))
	code, body := s.call("forwardMessage", url.Values{"chat_id": {"-100"}, "from_chat_id": {"4242"}, "message_id": {strconv.Itoa(id)}})
	if code != 200 {
		t.Fatalf("forwardMessage: %d %v", code, body)
	}
	forwarded := result(t, body)
	dice, _ := forwarded["dice"].(map[string]any)
	if dice["emoji"] != "🎰" || dice["value"] != float64(64) || forwarded["forward_origin"] == nil {
		t.Fatalf("forwarded = %v", forwarded)
	}
}

func TestBotCopyThrowsAgainAndIgnoresANewCaption(t *testing.T) {
	s := newStand(t, Options{})
	_, answer := s.sim("POST", "/sim/message", map[string]any{"dice": map[string]any{"emoji": "🎲", "value": 4}})
	id := strconv.Itoa(int(answer["message_id"].(float64)))
	code, body := s.call("copyMessage", url.Values{"chat_id": {"4242"}, "from_chat_id": {"4242"}, "message_id": {id}, "caption": {"four"}})
	if code != 200 {
		t.Fatalf("copyMessage: %d %v", code, body)
	}
	message := s.fake.Chat(4242).Messages[len(s.fake.Chat(4242).Messages)-1]
	if message.Dice == nil || message.Caption != "" || message.Text != "" {
		t.Fatalf("copy caption changed the throw: %+v", message)
	}
	if message.Dice.Emoji != "🎲" || message.Dice.Value < 1 || message.Dice.Value > 6 {
		t.Fatalf("copy did not throw again: %+v", message.Dice)
	}

	_, textMessageID := s.fake.InjectMessage(IncomingMessage{Text: "plain"})
	textID := strconv.Itoa(textMessageID)
	code, body = s.call("copyMessage", url.Values{"chat_id": {"4242"}, "from_chat_id": {"4242"}, "message_id": {textID}, "caption": {"caption"}})
	if code != 200 {
		t.Fatalf("copyMessage text: %d %v", code, body)
	}
	message = s.fake.Chat(4242).Messages[len(s.fake.Chat(4242).Messages)-1]
	if message.Text != "plain" || message.Caption != "" {
		t.Fatalf("copy caption changed text: %+v", message)
	}
}

func TestBotCannotEditTheContentOfAForwardedThrow(t *testing.T) {
	s := newStand(t, Options{})
	_, answer := s.sim("POST", "/sim/message", map[string]any{"dice": map[string]any{"emoji": "🎲", "value": 4}})
	id := strconv.Itoa(int(answer["message_id"].(float64)))
	for _, relay := range []string{"forwardMessage", "copyMessage"} {
		code, body := s.call(relay, url.Values{"chat_id": {"4242"}, "from_chat_id": {"4242"}, "message_id": {id}})
		if code != 200 {
			t.Fatalf("%s: %d %v", relay, code, body)
		}
		own := strconv.Itoa(int(result(t, body)["message_id"].(float64)))
		code, body = s.call("editMessageText", url.Values{"chat_id": {"4242"}, "message_id": {own}, "text": {"four"}})
		if code != 400 || body["description"] != "Bad Request: message can't be edited" {
			t.Fatalf("%s editMessageText: %d %v", relay, code, body)
		}
		code, body = s.call("editMessageCaption", url.Values{"chat_id": {"4242"}, "message_id": {own}, "caption": {"four"}})
		if code != 400 || body["description"] != "Bad Request: message can't be edited" {
			t.Fatalf("%s editMessageCaption: %d %v", relay, code, body)
		}
		code, body = s.upload("editMessageMedia", map[string]string{
			"chat_id":    "4242",
			"message_id": own,
			"media":      `{"type":"document","media":"attach://doc","caption":"four"}`,
		}, "doc", "four.txt", []byte("four"))
		if code != 400 || body["description"] != "Bad Request: message media can't be edited" {
			t.Fatalf("%s editMessageMedia: %d %v", relay, code, body)
		}
		message := s.fake.Chat(4242).Messages[len(s.fake.Chat(4242).Messages)-1]
		if message.Dice == nil || message.Text != "" || message.Document != nil {
			t.Fatalf("%s edit changed the throw: %+v", relay, message)
		}
		if relay == "copyMessage" {
			markup := `{"inline_keyboard":[[{"text":"Again","callback_data":"again"}]]}`
			code, body = s.call("editMessageReplyMarkup", url.Values{"chat_id": {"4242"}, "message_id": {own}, "reply_markup": {markup}})
			if code != 200 {
				t.Fatalf("copy editMessageReplyMarkup: %d %v", code, body)
			}
		}
	}
}

func TestInjectMessageDrawsAndCopiesTheThrow(t *testing.T) {
	s := newStand(t, Options{})
	throw := &botapi.Dice{Emoji: "🎳"}
	s.fake.InjectMessage(IncomingMessage{Dice: throw})
	if throw.Value != 0 {
		t.Fatalf("InjectMessage changed the caller's throw: %+v", throw)
	}
	got := s.fake.Chat(4242).Messages[0].Dice
	if got == nil || got.Emoji != "🎳" || got.Value < 1 || got.Value > 6 {
		t.Fatalf("stored throw = %+v", got)
	}
	throw.Value = 99
	if again := s.fake.Chat(4242).Messages[0].Dice; again.Value == 99 {
		t.Fatal("the stored throw shares the caller's pointer")
	}
}
