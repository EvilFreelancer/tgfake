package server

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"
)

// The simulation API decodes JSON numbers as float64. Telegram ids and Unix
// timestamps are large enough that formatting them as text gives scientific
// notation, so these tests send them as JSON numbers.

func TestConfigureChatAcceptsNumericBotIDFromGetMe(t *testing.T) {
	s := newStand(t, Options{})
	_, me := s.call("getMe", url.Values{})
	botID := me["result"].(map[string]any)["id"]
	if botID != float64(DefaultBotID) {
		t.Fatalf("getMe id: %v", botID)
	}
	code, body := s.sim("POST", "/sim/chat/configure", map[string]any{
		"chat":    map[string]any{"id": -100, "type": "supergroup"},
		"members": []map[string]any{{"status": "administrator", "user": map[string]any{"id": botID, "is_bot": true}, "can_manage_topics": true}},
	})
	if code != http.StatusOK {
		t.Fatalf("configure: %d %v", code, body)
	}
	code, body = s.call("getChatMember", url.Values{"chat_id": {"-100"}, "user_id": {fmt.Sprint(DefaultBotID)}})
	if code != http.StatusOK {
		t.Fatalf("getChatMember: %d %v", code, body)
	}
	member := body["result"].(map[string]any)
	if member["status"] != "administrator" || member["user"].(map[string]any)["id"] != float64(DefaultBotID) || member["can_manage_topics"] != true {
		t.Fatalf("member: %v", member)
	}
}

func TestConfigureChatAcceptsLongNegativeChatID(t *testing.T) {
	s := newStand(t, Options{})
	code, body := s.sim("POST", "/sim/chat/configure", map[string]any{
		"chat":    map[string]any{"id": -100000004242, "type": "supergroup", "title": "Long"},
		"members": []map[string]any{{"status": "member", "user": map[string]any{"id": 4242}}},
	})
	if code != http.StatusOK {
		t.Fatalf("configure: %d %v", code, body)
	}
	code, body = s.call("getChat", url.Values{"chat_id": {"-100000004242"}})
	if code != http.StatusOK || body["result"].(map[string]any)["id"] != float64(-100000004242) {
		t.Fatalf("getChat: %d %v", code, body)
	}
}

func TestConfigureChatKeepsDecimalStringIDs(t *testing.T) {
	s := newStand(t, Options{})
	code, body := s.sim("POST", "/sim/chat/configure", map[string]any{
		"chat":    map[string]any{"id": "-100000004242", "type": "supergroup"},
		"members": []map[string]any{{"status": "administrator", "user": map[string]any{"id": "7000000001", "is_bot": true}}},
	})
	if code != http.StatusOK {
		t.Fatalf("configure: %d %v", code, body)
	}
	code, body = s.call("getChatMember", url.Values{"chat_id": {"-100000004242"}, "user_id": {"7000000001"}})
	if code != http.StatusOK || body["result"].(map[string]any)["status"] != "administrator" {
		t.Fatalf("getChatMember: %d %v", code, body)
	}
}

func TestConfigureChatRefusesInvalidIDs(t *testing.T) {
	for name, tc := range map[string]struct {
		chatID, userID any
		problem        string
	}{
		"fractional chat id": {-100.5, 4242, "chat requires a non-zero id and a Telegram chat type"},
		"zero chat id":       {0, 4242, "chat requires a non-zero id and a Telegram chat type"},
		"fractional user id": {-100, 4242.5, "member requires a user with a positive id"},
		"fractional string":  {-100, "4242.5", "member requires a user with a positive id"},
		"zero user id":       {-100, 0, "member requires a user with a positive id"},
		"negative user id":   {-100, -4242, "member requires a user with a positive id"},
		"user id too large":  {-100, 1e19, "member requires a user with a positive id"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newStand(t, Options{})
			code, body := s.sim("POST", "/sim/chat/configure", map[string]any{
				"chat":    map[string]any{"id": tc.chatID, "type": "supergroup"},
				"members": []map[string]any{{"status": "member", "user": map[string]any{"id": tc.userID}}},
			})
			if code != http.StatusBadRequest || body["error"] != tc.problem {
				t.Fatalf("configure: %d %v", code, body)
			}
		})
	}
}

func TestConfiguredUntilDateExpires(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	s := newStand(t, Options{Now: func() time.Time { return start }})
	code, body := s.sim("POST", "/sim/chat/configure", map[string]any{
		"chat":    map[string]any{"id": -100, "type": "supergroup"},
		"members": []map[string]any{{"status": "kicked", "user": map[string]any{"id": 42}, "until_date": start.Add(time.Hour).Unix()}},
	})
	if code != http.StatusOK {
		t.Fatalf("configure: %d %v", code, body)
	}
	if code, body := s.sim("POST", "/sim/clock/advance", map[string]any{"seconds": 3601}); code != http.StatusOK {
		t.Fatalf("advance: %d %v", code, body)
	}
	_, body = s.call("getChatMember", url.Values{"chat_id": {"-100"}, "user_id": {"42"}})
	if status := body["result"].(map[string]any)["status"]; status != "left" {
		t.Fatalf("after until_date: %v", status)
	}
}
