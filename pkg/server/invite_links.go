package server

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type chatInviteLink struct {
	chatID      int64
	name        string
	expires     int64
	memberLimit int
	joinRequest bool
	revoked     bool
}

func (s *Server) manageInviteLinks(w http.ResponseWriter, method string, params url.Values) {
	s.mu.Lock()
	chatID, ok := chatIDOf(params)
	if !ok {
		chatID, _ = s.chatByUsernameLocked(params.Get("chat_id"))
	}
	chat := s.chats[chatID]
	if status, problem := s.chatWriteAccessProblemLocked(chat); problem != "" {
		s.mu.Unlock()
		s.writeError(w, method, params, status, problem, 0)
		return
	}
	bot := chat.members[s.opts.BotID]
	switch {
	case chat.typ == "private":
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: can't invite members to a private chat", 0)
		return
	case bot["status"] != "creator" && (bot["status"] != "administrator" || bot["can_invite_users"] != true):
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: not enough rights to manage chat invite link", 0)
		return
	}

	id, link, problem := s.manageInviteLinkLocked(chatID, strings.ToLower(method), params)
	if problem != "" {
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, problem, 0)
		return
	}
	result := s.inviteLinkObject(id, link)
	s.mu.Unlock()
	s.writeResult(w, method, params, result)
}

func (s *Server) manageInviteLinkLocked(chatID int64, method string, params url.Values) (string, chatInviteLink, string) {
	id := params.Get("invite_link")
	link := chatInviteLink{chatID: chatID}
	if method != "createchatinvitelink" {
		if id == "" {
			return "", link, "Bad Request: invite link must be non-empty"
		}
		existing, ok := s.inviteLinks[id]
		if !ok || existing.chatID != chatID || existing.revoked {
			return "", link, "Bad Request: INVITE_HASH_EXPIRED"
		}
		link = existing
	}
	if method == "revokechatinvitelink" {
		link.revoked = true
	} else {
		link.name = cutRunes(strings.TrimSpace(params.Get("name")), 32)
		link.expires = max(0, integerOf(params.Get("expire_date")))
		link.memberLimit = max(0, atoi(params.Get("member_limit")))
		link.joinRequest = truthy(params.Get("creates_join_request"))
		if link.joinRequest && link.memberLimit > 0 {
			return "", link, "Bad Request: member limit can't be specified for links requiring administrator approval"
		}
		if link.memberLimit > 99999 {
			return "", link, "Bad Request: USERS_TOO_MUCH"
		}
	}
	if method == "createchatinvitelink" {
		s.nextInviteLink++
		id = "https://t.me/+tgfake-" + strconv.Itoa(s.nextInviteLink)
	}
	s.inviteLinks[id] = link
	return id, link, ""
}

func (s *Server) inviteLinkObject(id string, link chatInviteLink) map[string]any {
	object := map[string]any{
		"invite_link": id, "creator": userWire(*s.botUser()), "is_primary": false,
		"creates_join_request": link.joinRequest, "is_revoked": link.revoked,
	}
	if link.name != "" {
		object["name"] = link.name
	}
	if link.expires != 0 {
		object["expire_date"] = link.expires
	}
	if link.memberLimit != 0 {
		object["member_limit"] = link.memberLimit
	}
	return object
}

func (s *Server) inviteForJoinLocked(chat *chatState, userID int64, id string, request bool) (map[string]any, error) {
	link, ok := s.inviteLinks[id]
	now := s.now()
	if !ok || link.chatID != chat.id || s.migrations[chat.id] != 0 ||
		link.revoked || (link.expires != 0 && link.expires <= now.Unix()) {
		return nil, fmt.Errorf("invite link is not active for this chat")
	}
	if link.joinRequest != request {
		return nil, fmt.Errorf("invite link does not support this kind of join")
	}
	expireMemberLocked(chat, userID, now)
	member := chat.members[userID]
	if member["status"] == "kicked" || presentChatMember(member) {
		return nil, fmt.Errorf("user cannot join from their current membership status")
	}
	if link.memberLimit > 0 {
		count := 0
		for idOfMember, joinedBy := range chat.invitedBy {
			if joinedBy != id {
				continue
			}
			expireMemberLocked(chat, idOfMember, now)
			if presentChatMember(chat.members[idOfMember]) {
				count++
			}
		}
		if count >= link.memberLimit {
			return nil, fmt.Errorf("invite link reached its member limit")
		}
	}
	return s.inviteLinkObject(id, link), nil
}

func presentChatMember(member map[string]any) bool {
	switch member["status"] {
	case "creator", "administrator", "member":
		return true
	case "restricted":
		return member["is_member"] == true
	default:
		return false
	}
}
