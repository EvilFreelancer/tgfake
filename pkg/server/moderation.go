package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/EvilFreelancer/tgfake/pkg/botapi"
)

var permissionFields = []string{
	"can_send_messages", "can_send_audios", "can_send_documents", "can_send_photos",
	"can_send_videos", "can_send_video_notes", "can_send_voice_notes", "can_send_polls",
	"can_send_other_messages", "can_add_web_page_previews", "can_change_info",
	"can_invite_users", "can_pin_messages", "can_manage_topics",
	"can_edit_tag",
}

var administratorFields = []string{
	"is_anonymous", "can_manage_chat", "can_delete_messages", "can_manage_video_chats",
	"can_restrict_members", "can_promote_members", "can_change_info", "can_invite_users",
	"can_post_messages", "can_edit_messages", "can_pin_messages", "can_post_stories",
	"can_edit_stories", "can_delete_stories", "can_manage_topics", "can_manage_direct_messages",
}

func boolFields(params url.Values, fields []string) map[string]any {
	out := make(map[string]any, len(fields))
	for _, field := range fields {
		out[field] = truthy(params.Get(field))
	}
	return out
}

func permissionsOf(params url.Values) (map[string]any, bool) {
	var permissions map[string]any
	if raw := strings.TrimSpace(params.Get("permissions")); raw != "" {
		if json.Unmarshal([]byte(raw), &permissions) != nil || permissions == nil {
			return nil, false
		}
	} else {
		permissions = boolFields(params, permissionFields)
	}
	for _, field := range permissionFields {
		permissions[field] = truthyValue(permissions[field])
	}
	return permissions, true
}

func truthyValue(value any) bool {
	switch value := value.(type) {
	case bool:
		return value
	case string:
		return truthy(value)
	default:
		return false
	}
}

// expandPermissions applies Telegram's legacy dependent-permission rules.
func expandPermissions(p map[string]any, independent bool) {
	if independent {
		return
	}
	if p["can_send_messages"] == true {
		for _, field := range []string{"can_send_audios", "can_send_documents", "can_send_photos", "can_send_videos", "can_send_video_notes", "can_send_voice_notes"} {
			p[field] = true
		}
	}
	if p["can_send_other_messages"] == true {
		p["can_send_messages"] = true
		p["can_send_polls"] = true
		for _, field := range []string{"can_send_audios", "can_send_documents", "can_send_photos", "can_send_videos", "can_send_video_notes", "can_send_voice_notes"} {
			p[field] = true
		}
	}
	if p["can_add_web_page_previews"] == true {
		p["can_send_messages"] = true
	}
}

func allPermissions(p map[string]any) bool {
	for _, field := range permissionFields {
		// can_edit_tag controls whether a restricted member may edit their
		// member tag; Telegram does not require it when lifting restrictions.
		if field == "can_edit_tag" {
			continue
		}
		if p[field] != true {
			return false
		}
	}
	return true
}

func (s *Server) normalizedUntil(raw string) int64 {
	until, _ := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	delta := time.Unix(until, 0).Sub(s.now())
	if until == 0 || delta < 30*time.Second || delta > 366*24*time.Hour {
		return 0
	}
	return until
}

func (s *Server) moderateChat(w http.ResponseWriter, method string, params url.Values) {
	chatID, ok := chatIDOf(params)
	if !ok {
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: chat_id is empty", 0)
		return
	}
	s.mu.Lock()
	chat := s.chats[chatID]
	if chat == nil {
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: chat not found", 0)
		return
	}
	lower := strings.ToLower(method)
	if (lower == "restrictchatmember" || lower == "promotechatmember" || lower == "setchatpermissions" || lower == "setchatadministratorcustomtitle") && chat.typ != "supergroup" {
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: method is available only for supergroups", 0)
		return
	}
	if problem := s.moderationRightsProblemLocked(chat, lower); problem != "" {
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, problem, 0)
		return
	}
	if lower == "setchatpermissions" {
		permissions, valid := permissionsOf(params)
		if !valid {
			s.mu.Unlock()
			s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: can't parse chat permissions JSON object", 0)
			return
		}
		expandPermissions(permissions, truthy(params.Get("use_independent_chat_permissions")))
		chat.info["permissions"] = permissions
		s.mu.Unlock()
		s.writeResult(w, method, params, true)
		return
	}
	userID := integerOf(params.Get("user_id"))
	if userID == s.opts.BotID {
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: PARTICIPANT_ID_INVALID", 0)
		return
	}
	expireMemberLocked(chat, userID, s.now())
	member := chat.members[userID]
	if userID <= 0 || member == nil {
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: user not found", 0)
		return
	}
	oldMember := cloneMap(member)
	if status := stringOf(member["status"]); status == "creator" && lower != "setchatadministratorcustomtitle" {
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: can't remove chat owner", 0)
		return
	} else if status == "administrator" && (lower == "restrictchatmember" || lower == "banchatmember") {
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: user is an administrator of the chat", 0)
		return
	}
	switch lower {
	case "restrictchatmember":
		permissions, valid := permissionsOf(params)
		if !valid {
			s.mu.Unlock()
			s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: can't parse chat permissions JSON object", 0)
			return
		}
		expandPermissions(permissions, truthy(params.Get("use_independent_chat_permissions")))
		if allPermissions(permissions) {
			member = map[string]any{"status": "member", "user": member["user"]}
		} else {
			member = map[string]any{"status": "restricted", "user": member["user"], "is_member": true, "until_date": s.normalizedUntil(params.Get("until_date"))}
			for key, value := range permissions {
				member[key] = value
			}
		}
		chat.members[userID] = member
	case "banchatmember":
		chat.members[userID] = map[string]any{"status": "kicked", "user": member["user"], "until_date": s.normalizedUntil(params.Get("until_date"))}
	case "unbanchatmember":
		if !truthy(params.Get("only_if_banned")) || member["status"] == "kicked" {
			chat.members[userID] = map[string]any{"status": "left", "user": member["user"]}
		}
	case "promotechatmember":
		rights := boolFields(params, administratorFields)
		promoted := false
		for _, value := range rights {
			promoted = promoted || value == true
		}
		if !promoted {
			chat.members[userID] = map[string]any{"status": "member", "user": member["user"]}
		} else {
			rights["status"], rights["user"], rights["can_be_edited"] = "administrator", member["user"], true
			chat.members[userID] = rights
		}
	case "setchatadministratorcustomtitle":
		member["custom_title"] = params.Get("custom_title")
	}
	if lower != "setchatadministratorcustomtitle" {
		updated := s.memberUpdatedLocked(chat, *s.botUser(), oldMember, chat.members[userID], nil)
		s.pushMembershipUpdateLocked(userID, updated)
	}
	s.mu.Unlock()
	s.writeResult(w, method, params, true)
}

func chatInfoField(lowerMethod string) string {
	switch lowerMethod {
	case "setchattitle":
		return "title"
	case "setchatdescription":
		return "description"
	default:
		return ""
	}
}

// setChatInfo implements setChatTitle and setChatDescription. Both rename or
// annotate a group, supergroup or channel; a private chat has neither.
func (s *Server) setChatInfo(w http.ResponseWriter, method string, params url.Values) {
	lower := strings.ToLower(method)
	raw := strings.TrimSpace(params.Get("chat_id"))
	if raw == "" {
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: chat_id is empty", 0)
		return
	}
	s.mu.Lock()
	chatID, ok := chatIDOf(params)
	if !ok {
		chatID, ok = s.chatByUsernameLocked(raw)
	}
	chat := s.chats[chatID]
	if !ok || chat == nil {
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: chat not found", 0)
		return
	}
	if chat.typ != "private" {
		expireMemberLocked(chat, s.opts.BotID, s.now())
		member := chat.members[s.opts.BotID]
		var reason string
		switch {
		case member["status"] == "kicked":
			reason = "Forbidden: bot was kicked from the "
		case member["status"] == "left" || (member["status"] == "restricted" && member["is_member"] == false):
			reason = "Forbidden: bot is not a member of the "
		}
		if reason != "" {
			problem := reason + chat.typ + " chat"
			s.mu.Unlock()
			s.writeError(w, method, params, http.StatusForbidden, problem, 0)
			return
		}
	}
	// TDLib receives only the argument for the invoked setter.
	value, valid := cleanInputString(params.Get(chatInfoField(lower)))
	if !valid {
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: strings must be encoded in UTF-8", 0)
		return
	}
	var title string
	if lower == "setchattitle" {
		title = cleanChatTitle(value)
		if title == "" {
			s.mu.Unlock()
			s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: title must be non-empty", 0)
			return
		}
	}
	if chat.typ == "private" {
		s.mu.Unlock()
		if lower == "setchattitle" {
			s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: can't change private chat title", 0)
		} else {
			s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: can't change private chat description", 0)
		}
		return
	}
	if problem := s.moderationRightsProblemLocked(chat, lower); problem != "" {
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, problem, 0)
		return
	}
	if lower == "setchattitle" {
		if title == chat.title {
			s.mu.Unlock()
			s.writeResult(w, method, params, true)
			return
		}
		chat.title = title
		chat.info["title"] = title
		// Telegram announces a rename with a new_chat_title service message
		// the bot itself is the sender of.
		msg := &botapi.Message{From: s.botUser(), Chat: chat.wire(), Date: s.now().Unix(), NewChatTitle: title}
		stored := chat.appendLocked(msg, true, "", false)
		var update botapi.Update
		if chat.typ == "channel" {
			update.ChannelPost = stored.clone()
		} else {
			update.Message = stored.clone()
		}
		s.pushUpdateLocked(update)
		s.mu.Unlock()
		s.writeResult(w, method, params, true)
		return
	}
	description := stripEmptyCharacters(value, 255)
	current := stringOf(chat.info["description"])
	if description == current {
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: chat description is not modified", 0)
		return
	}
	if description == "" {
		delete(chat.info, "description")
	} else {
		chat.info["description"] = description
	}
	s.mu.Unlock()
	s.writeResult(w, method, params, true)
}

// cleanInputString follows TDLib's clean_input_string (misc.cpp:76-160), the
// request-level cleaning every input string passes before the managers see
// it: input that is not valid UTF-8 fails the request, control characters
// other than '\n' become spaces, '\r' is removed, and U+2028-U+202E -
// including RTLO - are dropped together with a few vertical-line marks.
func cleanInputString(value string) (string, bool) {
	if !utf8.ValidString(value) {
		return "", false
	}
	var b strings.Builder
	const lengthLimit = 35000
	b.Grow(min(len(value), lengthLimit))
	for _, r := range value {
		// TDLib discards the first code unit at cleaned size >= limit-3.
		// Before writing a whole rune, that is a byte offset >= limit-4.
		if b.Len() >= lengthLimit-4 {
			break
		}
		switch {
		case r == '\r':
			// removed entirely
		case r == '\n':
			b.WriteRune(r)
		case r < 32:
			b.WriteByte(' ')
		case r >= 0x2028 && r <= 0x202e:
			// line and paragraph separators, embedding marks and RTLO
		case r == 0x333 || r == 0x33f || r == 0x30a:
			// the vertical-line combining marks TDLib drops (\xcc[\xb3\xbf\x8a])
		default:
			b.WriteRune(r)
		}
	}
	return replaceOffendingCharacters(b.String()), true
}

// replaceOffendingCharacters follows TDLib's replace_offending_characters
// (misc.cpp:63-74): in a run of consecutive LRM/RLM marks (U+200E, U+200F)
// every mark but the last becomes a zero-width non-joiner (U+200C).
func replaceOffendingCharacters(value string) string {
	runes := []rune(value)
	isMark := func(r rune) bool { return r == '\u200e' || r == '\u200f' }
	for pos := 0; pos < len(runes); pos++ {
		if !isMark(runes[pos]) {
			continue
		}
		for pos+1 < len(runes) && isMark(runes[pos+1]) {
			runes[pos] = '\u200c'
			pos++
		}
	}
	return string(runes)
}

const tdTrimEdges = " \t\r\n\x00\v"

func cleanChatTitle(title string) string {
	words := strings.FieldsFunc(stripEmptyCharacters(title, 128), func(r rune) bool { return r == ' ' || r == '\n' || r == '\u00a0' })
	return strings.Trim(strings.Join(words, " "), tdTrimEdges)
}

// stripEmptyCharacters follows TDLib's strip_empty_characters. Zero-width
// marks make an otherwise empty value empty, but survive in visible text.
func stripEmptyCharacters(value string, limit int) string {
	value = strings.Map(func(r rune) rune {
		switch {
		case r >= 0x2000 && r <= 0x200a, r >= 0xe0000 && r <= 0xe007f:
			return ' '
		}
		switch r {
		case 0x1680, 0x180e, 0x202f, 0x205f, 0x2800, 0x3000, 0xfffc:
			return ' '
		}
		return r
	}, value)
	value = strings.Trim(truncateRunes(strings.Trim(value, tdTrimEdges), limit), tdTrimEdges)
	if strings.Trim(value, " \n\u200b\u200c\u200d\u200e\u200f\u202e\ufeff\u00a0") == "" {
		return ""
	}
	return value
}

// truncateRunes cuts s to at most n Unicode code points.
func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := []rune(s)
	return string(runes[:n])
}

func (s *Server) moderationRightsProblemLocked(chat *chatState, method string) string {
	bot := chat.members[s.opts.BotID]
	const topicRightsProblem = "Bad Request: not enough rights to create a topic"
	if bot["status"] == "creator" {
		return ""
	}
	admin := bot["status"] == "administrator"
	if method == "setchattitle" || method == "setchatdescription" {
		if admin && bot["can_change_info"] == true {
			return ""
		}
		if method == "setchattitle" {
			return "Bad Request: not enough rights to change chat title"
		}
		return "Bad Request: not enough rights to set chat description"
	}
	if !admin {
		if method == "createforumtopic" {
			return topicRightsProblem
		}
		return "Bad Request: CHAT_ADMIN_REQUIRED"
	}
	switch method {
	case "createforumtopic":
		if bot["can_manage_topics"] != true {
			return topicRightsProblem
		}

	case "restrictchatmember", "banchatmember", "unbanchatmember", "setchatpermissions":
		if bot["can_restrict_members"] != true {
			return "Bad Request: not enough rights to restrict/unrestrict chat member"
		}
	case "promotechatmember", "setchatadministratorcustomtitle":
		if bot["can_promote_members"] != true {
			return "Bad Request: not enough rights to promote/demote chat member"
		}
	}
	return ""
}

func expireMemberLocked(chat *chatState, userID int64, now time.Time) {
	member := chat.members[userID]
	if member == nil {
		return
	}
	until := integerOf(member["until_date"])
	if until <= 0 || now.Unix() < until {
		return
	}
	switch member["status"] {
	case "restricted":
		// TDLib DialogParticipant.cpp:595-604 keeps the membership
		// distinction when a restriction expires: a restricted member
		// becomes a plain member, a restricted non-member becomes left.
		if member["is_member"] == false {
			chat.members[userID] = map[string]any{"status": "left", "user": member["user"]}
		} else {
			chat.members[userID] = map[string]any{"status": "member", "user": member["user"]}
		}
	case "kicked":
		chat.members[userID] = map[string]any{"status": "left", "user": member["user"]}
	}
}

func expireMembersLocked(chat *chatState, now time.Time) {
	for userID := range chat.members {
		expireMemberLocked(chat, userID, now)
	}
}
