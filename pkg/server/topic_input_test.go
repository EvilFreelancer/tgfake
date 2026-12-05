package server

import (
	"net/url"
	"strings"
	"testing"
)

// The Bot API server cleans a request string with clean_input_string before
// TDLib reads it as a title: control characters become spaces, a carriage
// return and the invisible separators are dropped, and only then does
// clean_name collapse and trim what is left.
func TestCreateForumTopicNameRequestCleaning(t *testing.T) {
	s := newStand(t, Options{})
	configureTopicChat(t, s, -100, "supergroup", true, "creator", nil)

	// A name of invisible separators only is no name once the request is
	// cleaned, so the call is refused before a topic is opened.
	for _, name := range []string{"\u202a", "\u202a\u202e", "\u2028", "\u2029", " \u202a ", "\t", "\r", "\u0333"} {
		pendingBefore := len(s.fake.Calls("getUpdates"))
		code, b := s.call("createForumTopic", url.Values{"chat_id": {"-100"}, "name": {name}})
		if code != 400 || b["description"] != "Bad Request: name must be non-empty" {
			t.Fatalf("%q: %d %v", name, code, b)
		}
		if view := s.fake.Chat(-100); len(view.Messages) != 0 || len(s.fake.Calls("getUpdates")) != pendingBefore {
			t.Fatalf("%q: opened a topic: %+v", name, view)
		}
	}

	for in, want := range map[string]string{
		"A\tB":            "A B",
		"A\rB":            "AB",
		"A\u202aB":        "AB",
		"A\u2028B":        "AB",
		"A\u0333B":        "AB",
		"A\t \tB":         "A B",
		"  A\u202e  B  ":  "A B",
		"A\u200e\u200fB":  "A\u200c\u200fB",
		"A\u200b\u200cB ": "A\u200b\u200cB",
	} {
		code, b := s.call("createForumTopic", url.Values{"chat_id": {"-100"}, "name": {in}})
		if code != 200 {
			t.Fatalf("%q: %d %v", in, code, b)
		}
		if got := result(t, b)["name"]; got != want {
			t.Fatalf("%q became %q, want %q", in, got, want)
		}
	}
}

// The chat a message carries says is_forum only for a supergroup, the one chat
// type the Bot API serializes it for.
func TestMessageChatIsForumOnlyForSupergroups(t *testing.T) {
	for _, tc := range []struct {
		typ     string
		forum   bool
		isForum any
	}{
		{"supergroup", true, true},
		{"supergroup", false, nil},
		{"group", true, nil},
		{"channel", true, nil},
	} {
		s := newStand(t, Options{})
		configureTopicChat(t, s, -100, tc.typ, tc.forum, "creator", nil)
		code, b := s.call("sendMessage", url.Values{"chat_id": {"-100"}, "text": {"hi"}})
		if code != 200 {
			t.Fatalf("%s: %d %v", tc.typ, code, b)
		}
		chat := result(t, b)["chat"].(map[string]any)
		if chat["type"] != tc.typ {
			t.Fatalf("%s: type %v", tc.typ, chat["type"])
		}
		if chat["is_forum"] != tc.isForum {
			t.Fatalf("%s forum %v: is_forum %v, want %v", tc.typ, tc.forum, chat["is_forum"], tc.isForum)
		}
	}
}

// icon_color and icon_custom_emoji_id are read with td::to_integer, which takes
// the leading digits and nothing else: a leading plus or a word yields zero,
// and zero means the field was not given.
func TestCreateForumTopicNumericArgsParseLikeTDLib(t *testing.T) {
	s := newStand(t, Options{})
	configureTopicChat(t, s, -100, "supergroup", true, "creator", nil)

	for _, color := range []string{"garbage", "+1", "0x6FB9F0", " "} {
		code, b := s.call("createForumTopic", url.Values{"chat_id": {"-100"}, "name": {"Color " + color}, "icon_color": {color}})
		if code != 200 {
			t.Fatalf("icon_color %q: %d %v", color, code, b)
		}
		if got := result(t, b)["icon_color"]; got != float64(0x6FB9F0) {
			t.Fatalf("icon_color %q became %v", color, got)
		}
	}

	for _, emoji := range []string{"garbage", "+123", " ", "0"} {
		code, b := s.call("createForumTopic", url.Values{"chat_id": {"-100"}, "name": {"Emoji " + emoji}, "icon_custom_emoji_id": {emoji}})
		if code != 200 {
			t.Fatalf("icon_custom_emoji_id %q: %d %v", emoji, code, b)
		}
		if _, ok := result(t, b)["icon_custom_emoji_id"]; ok {
			t.Fatalf("icon_custom_emoji_id %q kept: %v", emoji, result(t, b))
		}
	}

	// The leading digits of a longer value are the number TDLib reads.
	code, b := s.call("createForumTopic", url.Values{"chat_id": {"-100"}, "name": {"Digits"}, "icon_custom_emoji_id": {"123abc"}})
	if code != 200 || result(t, b)["icon_custom_emoji_id"] != "123" {
		t.Fatalf("digits: %d %v", code, b)
	}
	// JSON numbers are read the same way, a leading plus included.
	code, b = callJSON(t, s, "createForumTopic", map[string]any{"chat_id": -100, "name": "JSON text", "icon_custom_emoji_id": "+123", "icon_color": "garbage"})
	if code != 200 || result(t, b)["icon_custom_emoji_id"] != nil || result(t, b)["icon_color"] != float64(0x6FB9F0) {
		t.Fatalf("JSON: %d %v", code, b)
	}
	if !strings.Contains(s.fake.Chat(-100).Text(), "[topic created: JSON text]") {
		t.Fatalf("transcript: %s", s.fake.Chat(-100).Text())
	}
}
