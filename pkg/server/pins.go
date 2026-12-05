package server

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/EvilFreelancer/tgfake/pkg/botapi"
)

// pinRightsProblemLocked is the administrator gate of pinChatMessage,
// unpinChatMessage and unpinAllChatMessages. Private chats have no gate:
// Telegram pins there without any membership. Elsewhere the bot must be the
// creator or an administrator, and a plain administrator needs the right
// Telegram's documentation names: can_pin_messages in groups and supergroups,
// can_edit_messages in channels. Caller holds s.mu.
func (s *Server) pinRightsProblemLocked(chat *chatState) string {
	if chat.typ == "private" {
		return ""
	}
	bot := chat.members[s.opts.BotID]
	if bot == nil || (bot["status"] != "administrator" && bot["status"] != "creator") {
		return "Bad Request: CHAT_ADMIN_REQUIRED"
	}
	if bot["status"] == "creator" {
		return ""
	}
	right := "can_pin_messages"
	if chat.typ == "channel" {
		right = "can_edit_messages"
	}
	if bot[right] != true {
		return "Bad Request: not enough rights to manage pinned messages in the chat"
	}
	return ""
}

// pinChatLocked resolves the chat and checks the pin rights gate shared by
// all three methods. Caller does not hold s.mu.
func (s *Server) pinGateLocked(chatID int64) (*chatState, string) {
	chat := s.chats[chatID]
	if chat == nil {
		return nil, "Bad Request: chat not found"
	}
	if problem := s.pinRightsProblemLocked(chat); problem != "" {
		return nil, problem
	}
	return chat, ""
}

func (s *Server) moderatePins(w http.ResponseWriter, method string, params url.Values) {
	chatID, ok := chatIDOf(params)
	if !ok {
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: chat_id is empty", 0)
		return
	}
	s.mu.Lock()
	chat, problem := s.pinGateLocked(chatID)
	if problem != "" {
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, problem, 0)
		return
	}
	switch strings.ToLower(method) {
	case "pinchatmessage":
		s.pinChatMessageLocked(w, method, params, chat)
	case "unpinchatmessage":
		s.unpinChatMessageLocked(w, method, params, chat)
	default:
		chat.pinned = nil
		chat.pinsTouched = true
		s.mu.Unlock()
		s.writeResult(w, method, params, true)
	}
}

func (s *Server) pinChatMessageLocked(w http.ResponseWriter, method string, params url.Values, chat *chatState) {
	msgID := atoi(params.Get("message_id"))
	target := chat.byID[msgID]
	if target == nil || target.deleted {
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: message to pin not found", 0)
		return
	}
	for _, id := range chat.pinned {
		if id == msgID {
			// Re-pinning a pinned message is a no-op success: Telegram does
			// not duplicate the pin nor post a second service message.
			s.mu.Unlock()
			s.writeResult(w, method, params, true)
			return
		}
	}
	chat.pinned = append(chat.pinned, msgID)
	chat.pinsTouched = true
	// The service message quotes the pinned message the way
	// reply_to_message does: the message itself without its own quote or
	// pin, so the wire shape cannot recurse.
	quote := target.quoted()
	quote.PinnedMessage = nil
	msg := &botapi.Message{
		From:          s.botUser(),
		Chat:          chat.wire(),
		Date:          s.now().Unix(),
		PinnedMessage: quote,
	}
	stored := chat.appendLocked(msg, true, "", false)
	s.pushUpdateLocked(botapi.Update{Message: stored.clone()})
	s.mu.Unlock()
	s.writeResult(w, method, params, true)
}

func (s *Server) unpinChatMessageLocked(w http.ResponseWriter, method string, params url.Values, chat *chatState) {
	msgID := 0
	if params.Get("message_id") != "" {
		msgID = atoi(params.Get("message_id"))
		target := chat.byID[msgID]
		if target == nil || target.deleted {
			s.mu.Unlock()
			s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: message to unpin not found", 0)
			return
		}
	} else {
		if len(chat.pinned) == 0 {
			s.mu.Unlock()
			s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: Message to unpin not found", 0)
			return
		}
		msgID = chat.pinned[len(chat.pinned)-1]
	}
	// Unpinning a message that is not pinned is a no-op success, the way
	// tdlib answers an unpin of a message it does not hold pinned.
	for i, id := range chat.pinned {
		if id == msgID {
			chat.pinned = append(chat.pinned[:i], chat.pinned[i+1:]...)
			break
		}
	}
	chat.pinsTouched = true
	s.mu.Unlock()
	s.writeResult(w, method, params, true)
}
