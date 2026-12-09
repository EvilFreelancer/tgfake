package server

import (
	"net/http"
	"net/url"
	"slices"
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
	if bot["status"] == "creator" {
		return ""
	}
	right := "can_pin_messages"
	if chat.typ == "channel" {
		right = "can_edit_messages"
	}
	if bot["status"] != "administrator" || bot[right] != true {
		return "Bad Request: not enough rights to manage pinned messages in the chat"
	}
	return ""
}

// chatWriteAccessProblemLocked checks whether the bot is still in the chat.
func (s *Server) chatWriteAccessProblemLocked(chat *chatState) (int, string) {
	if chat == nil {
		return 400, "Bad Request: chat not found"
	}
	if chat.typ != "private" {
		expireMemberLocked(chat, s.opts.BotID, s.now())
		bot := chat.members[s.opts.BotID]
		if bot["status"] == "kicked" {
			return 403, "Forbidden: bot was kicked from the " + chat.typ + " chat"
		}
		if bot == nil || bot["status"] == "left" || (bot["status"] == "restricted" && bot["is_member"] != true) {
			return 403, "Forbidden: bot is not a member of the " + chat.typ + " chat"
		}
	}
	return 0, ""
}

func (s *Server) moderatePins(w http.ResponseWriter, method string, params url.Values, chatID int64) {
	ref := params.Get("chat_id")
	if ref == "" {
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: chat_id is empty", 0)
		return
	}
	s.mu.Lock()
	if strings.HasPrefix(ref, "@") {
		chatID, _ = s.chatByUsernameLocked(ref)
	}
	chat := s.chats[chatID]
	status, problem := s.chatWriteAccessProblemLocked(chat)
	if problem == "" {
		problem = s.applyPinLocked(chat, strings.ToLower(method), pinMessageID(params.Get("message_id")))
		status = 400
	}
	s.mu.Unlock()
	if problem != "" {
		s.writeError(w, method, params, status, problem, 0)
		return
	}
	s.writeResult(w, method, params, true)
}

// Client::get_message_id uses td::to_integer<int32>: consume the decimal
// prefix with 32-bit arithmetic, then map negative results to zero.
func pinMessageID(raw string) int {
	return max(0, int(pinInteger[int32](raw)))
}

// td::to_integer consumes an optional minus and decimal digits without trimming.
func pinInteger[T int32 | int64](raw string) T {
	digits, negative := strings.CutPrefix(raw, "-")
	var id T
	for i := 0; i < len(digits) && digits[i] >= '0' && digits[i] <= '9'; i++ {
		id = id*10 + T(digits[i]-'0')
	}
	if negative {
		id = -id
	}
	return id
}

func (s *Server) applyPinLocked(chat *chatState, method string, msgID int) string {
	if method == "unpinallchatmessages" {
		if problem := s.pinRightsProblemLocked(chat); problem != "" {
			return problem
		}
		chat.pinned = nil
		chat.pinsTouched = true
		return ""
	}
	unpin := method == "unpinchatmessage"
	configuredID := chat.configuredPinID()
	// get_message_id maps absent, negative and nonnumeric IDs to the last-pin fallback.
	if unpin && msgID <= 0 {
		msgID = chat.latestPinID()
		if msgID == 0 {
			msgID = configuredID
		}
	}
	target := chat.byID[msgID]
	if (target == nil || target.deleted) && (msgID <= 0 || msgID != configuredID) {
		if !unpin {
			return "Bad Request: message to pin not found"
		}
		return "Bad Request: message to unpin not found"
	}
	if problem := s.pinRightsProblemLocked(chat); problem != "" {
		return problem
	}
	if target != nil && isPinServiceMessage(target.msg) {
		return "Bad Request: service messages can't be pinned"
	}
	if unpin {
		if i := slices.Index(chat.pinned, msgID); i >= 0 {
			chat.pinned = slices.Delete(chat.pinned, i, i+1)
		}
		if msgID == configuredID {
			chat.pinsTouched = true
		}
		return ""
	}
	if msgID != configuredID && !slices.Contains(chat.pinned, msgID) {
		s.addPinLocked(chat, target)
	}
	return ""
}

func (s *Server) addPinLocked(chat *chatState, target *storedMessage) {
	chat.pinned = append(chat.pinned, target.msg.MessageID)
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
	if chat.typ == "channel" {
		msg.From = nil
		msg.SenderChat = copyPointer(&msg.Chat)
	}
	stored := chat.appendLocked(msg, true, "", false)
	update := botapi.Update{Message: stored.clone()}
	if chat.typ == "channel" {
		update.ChannelPost, update.Message = update.Message, nil
	}
	s.pushUpdateLocked(update)
}

// latestPinID selects by message sending order, not the order of pin calls.
func (c *chatState) latestPinID() int {
	latest := 0
	for _, id := range c.pinned {
		if id > latest {
			latest = id
		}
	}
	return latest
}

func (c *chatState) configuredPinID() int {
	if c.pinsTouched {
		return 0
	}
	pin, _ := c.info["pinned_message"].(map[string]any)
	return int(integerOf(pin["message_id"]))
}

func isPinServiceMessage(m botapi.Message) bool {
	return m.PinnedMessage != nil || len(m.NewChatMembers) > 0 || m.LeftChatMember != nil ||
		m.MigrateToChatID != 0 || m.MigrateFromChatID != 0 || m.WebAppData != nil || m.SuccessfulPayment != nil || m.RefundedPayment != nil
}
