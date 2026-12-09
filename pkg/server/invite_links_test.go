package server

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/EvilFreelancer/tgfake/pkg/botapi"
)

func TestInviteLinks_JoinAttributionAndRevocation(t *testing.T) {
	s := moderationStand(t)
	s.fake.SetAllowedUpdates([]string{"chat_member", "chat_join_request"})
	params := url.Values{"chat_id": {"-100"}, "name": {"starter"}, "member_limit": {"1"}}
	if code, body := s.call("createChatInviteLink", params); code != http.StatusBadRequest ||
		body["description"] != "Bad Request: not enough rights to manage chat invite link" {
		t.Fatalf("unprivileged create: %d %v", code, body)
	}
	if _, _, err := s.fake.InjectMemberLifecycle(MemberLifecycle{
		ChatID: -100, Action: "promote", User: botapi.User{ID: 7001, IsBot: true},
		Rights: map[string]bool{"can_invite_users": true},
	}); err != nil {
		t.Fatal(err)
	}
	status, body := s.call("createChatInviteLink", params)
	if status != http.StatusOK {
		t.Fatalf("createChatInviteLink: %d %v", status, body)
	}
	link := result(t, body)["invite_link"].(string)
	join := func(id int, want int) {
		t.Helper()
		code, body := s.sim("POST", "/sim/member", map[string]any{
			"chat_id": -100, "action": "join", "user": map[string]any{"id": id}, "invite_link_url": link,
		})
		if code != want {
			t.Fatalf("join %d: %d %v, want %d", id, code, body, want)
		}
	}
	join(81, http.StatusOK)
	join(82, http.StatusBadRequest)
	if _, _, err := s.fake.InjectMemberLifecycle(MemberLifecycle{ChatID: -100, Action: "leave", User: botapi.User{ID: 81}}); err != nil {
		t.Fatal(err)
	}
	join(82, http.StatusOK)
	params.Set("invite_link", link)
	params.Set("name", "campaign")
	params.Del("member_limit")
	params.Set("creates_join_request", "true")
	status, body = s.call("editChatInviteLink", params)
	if status != http.StatusOK || result(t, body)["name"] != "campaign" {
		t.Fatalf("editChatInviteLink: %d %v", status, body)
	}
	join(83, http.StatusBadRequest)
	status, body = s.sim("POST", "/sim/join-request", map[string]any{
		"chat_id": -100, "user": map[string]any{"id": 83}, "invite_link_url": link,
	})
	if status != http.StatusOK {
		t.Fatalf("join request: %d %v", status, body)
	}
	s.fake.mu.Lock()
	request := s.fake.joinRequests[-100][83]
	s.fake.mu.Unlock()
	if request == nil || request.InviteLink["invite_link"] != link || request.InviteLink["name"] != "campaign" {
		t.Fatalf("missing link attribution: %v", request)
	}
	if code, body := s.call("approveChatJoinRequest", url.Values{"chat_id": {"-100"}, "user_id": {"83"}}); code != http.StatusOK {
		t.Fatalf("approve: %d %v", code, body)
	}
	if code, body := s.call("revokeChatInviteLink", params); code != http.StatusOK || result(t, body)["is_revoked"] != true {
		t.Fatalf("revokeChatInviteLink: %d %v", code, body)
	}
	if code, body := s.sim("POST", "/sim/join-request", map[string]any{
		"chat_id": -100, "user": map[string]any{"id": 84}, "invite_link_url": link,
	}); code != http.StatusBadRequest {
		t.Fatalf("revoked link: %d %v", code, body)
	}
	_, body = s.call("getUpdates", nil)
	for _, update := range updates(t, body) {
		member, _ := update["chat_member"].(map[string]any)
		got, _ := member["invite_link"].(map[string]any)
		if got["invite_link"] == link && got["name"] == "starter" {
			return
		}
	}
	t.Fatal("original join update lost its link snapshot")
}
