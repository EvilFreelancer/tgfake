package server

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/EvilFreelancer/tgfake/pkg/botapi"
)

// IncomingMessage is a message a person types into a chat. Zero fields take
// the defaults of a private chat with one test user: user 4242 "alice", whose
// private chat carries her own id, as Telegram numbers them.
type IncomingMessage struct {
	ChatID    int64  `json:"chat_id,omitempty"`
	ChatType  string `json:"chat_type,omitempty"` // private (default), group, supergroup
	ChatTitle string `json:"chat_title,omitempty"`
	UserID    int64  `json:"user_id,omitempty"`
	Username  string `json:"username,omitempty"`
	FirstName string `json:"first_name,omitempty"`
	Text      string `json:"text"`
	// ReplyToMessageID makes the message a reply to one already in the chat.
	ReplyToMessageID int `json:"reply_to_message_id,omitempty"`
	// Mention prefixes the text with the bot's @username, which is how a
	// group message addresses the bot.
	Mention             bool                   `json:"mention,omitempty"`
	SenderChat          *botapi.Chat           `json:"sender_chat,omitempty"`
	IsAutomaticForward  bool                   `json:"is_automatic_forward,omitempty"`
	ForwardOrigin       *botapi.MessageOrigin  `json:"forward_origin,omitempty"`
	Entities            []botapi.MessageEntity `json:"entities,omitempty"`
	HasProtectedContent bool                   `json:"has_protected_content,omitempty"`
	Sticker             *botapi.Sticker        `json:"sticker,omitempty"`
	MessageThreadID     int                    `json:"message_thread_id,omitempty"`
	IsTopicMessage      bool                   `json:"is_topic_message,omitempty"`
	// Dice makes the message a throw of an animated emoji, with no text. In a Go
	// fixture a zero Value is drawn from the emoji's range, no Emoji throws the die.
	Dice *botapi.Dice `json:"dice,omitempty"`
}

// IncomingCallback is a tap on an inline keyboard button. The button is
// named by its callback_data, or by Label, the visible text (a "✓ " prefix
// is ignored); with MessageID zero the newest message carrying a keyboard is
// the one tapped.
type IncomingCallback struct {
	ChatID    int64  `json:"chat_id,omitempty"`
	UserID    int64  `json:"user_id,omitempty"`
	Username  string `json:"username,omitempty"`
	FirstName string `json:"first_name,omitempty"`
	MessageID int    `json:"message_id,omitempty"`
	Data      string `json:"data,omitempty"`
	Label     string `json:"label,omitempty"`
}

const (
	defaultUserID    = int64(4242)
	defaultUsername  = "alice"
	defaultFirstName = "Alice"
	defaultGroupName = "Fake group"
)

// commandPattern is the leading token that becomes a bot_command entity.
var commandPattern = regexp.MustCompile(`^/[A-Za-z0-9_]+(?:@[A-Za-z0-9_]+)?`)

func (in *IncomingMessage) normalize() {
	if in.UserID == 0 {
		in.UserID = defaultUserID
	}
	if in.Username == "" && in.UserID == defaultUserID {
		in.Username = defaultUsername
	}
	if in.FirstName == "" {
		if in.Username != "" {
			first, rest := firstRune(in.Username)
			in.FirstName = strings.ToUpper(first) + rest
		} else {
			in.FirstName = defaultFirstName
		}
	}
	in.ChatType = strings.ToLower(strings.TrimSpace(in.ChatType))
	if in.ChatType == "" {
		in.ChatType = "private"
	}
	if in.ChatID == 0 {
		if in.ChatType == "private" {
			in.ChatID = in.UserID
		} else {
			in.ChatID = -100_000_000_000 - in.UserID
		}
	}
	if in.ChatTitle == "" && in.ChatType != "private" {
		in.ChatTitle = defaultGroupName
	}
}

// InjectMessage delivers a user message: it lands in the chat transcript and
// becomes the next update. It returns the update id and the message id.
func (s *Server) InjectMessage(in IncomingMessage) (updateID, messageID int) {
	in.normalize()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.injectMessageLocked(in)
}

// incomingMessageProblem enforces membership for the simulation HTTP API.
// Direct InjectMessage remains a low-level fixture helper for Go tests.
func (s *Server) incomingMessageProblem(in IncomingMessage) string {
	in.normalize()
	s.mu.Lock()
	defer s.mu.Unlock()
	chat := s.chats[in.ChatID]
	if chat == nil {
		return ""
	}
	expireMemberLocked(chat, in.UserID, s.now())
	member := chat.members[in.UserID]
	if member == nil {
		return ""
	}
	switch member["status"] {
	case "left", "kicked":
		return "sender is not a member of the chat"
	case "restricted":
		if member["is_member"] == false {
			return "sender is not a member of the chat"
		}
		if member["can_send_messages"] != true {
			return "sender is restricted from sending messages"
		}
	}
	return ""
}

func (s *Server) injectMessageLocked(in IncomingMessage) (updateID, messageID int) {
	from := &botapi.User{ID: in.UserID, FirstName: in.FirstName, Username: in.Username}
	if in.SenderChat != nil && in.SenderChat.ID == in.ChatID {
		from = &botapi.User{ID: 1087968824, IsBot: true, FirstName: "Group", Username: "GroupAnonymousBot"}
	} else if in.SenderChat != nil {
		from = nil
	}
	text := in.Text
	entities := append([]botapi.MessageEntity(nil), in.Entities...)
	if in.Mention {
		mention := "@" + s.opts.BotUsername
		text = mention + " " + text
		entities = append(entities, botapi.MessageEntity{Type: "mention", Offset: 0, Length: utf16Len(mention)})
	}
	if m := commandPattern.FindString(text); m != "" {
		entities = append(entities, botapi.MessageEntity{Type: "bot_command", Offset: 0, Length: utf16Len(m)})
	}

	chat := s.ensureChatLocked(in.ChatID, in.ChatType, in.ChatTitle, from)
	msg := &botapi.Message{
		From:                from,
		Chat:                chat.wire(),
		Date:                s.now().Unix(),
		Text:                text,
		Entities:            entities,
		SenderChat:          in.SenderChat,
		IsAutomaticForward:  in.IsAutomaticForward,
		ForwardOrigin:       in.ForwardOrigin,
		HasProtectedContent: in.HasProtectedContent,
		Sticker:             in.Sticker,
		Dice:                thrownDice(in.Dice),
		MessageThreadID:     in.MessageThreadID,
		IsTopicMessage:      in.IsTopicMessage,
	}
	if in.ReplyToMessageID != 0 {
		if target := chat.byID[in.ReplyToMessageID]; target != nil {
			msg.ReplyToMessage = chat.replyQuoteLocked(target)
		}
	}
	if chat.forceReply != nil && in.ReplyToMessageID == chat.forceReply.MessageID {
		chat.forceReply = nil
	}
	stored := chat.appendLocked(msg, false, "", false)
	upd := s.pushUpdateLocked(botapi.Update{Message: stored.clone()})
	return upd, stored.msg.MessageID
}

// InjectCallback delivers a button tap. It fails when the chat, the message
// or the button cannot be found.
func (s *Server) InjectCallback(in IncomingCallback) (updateID int, callbackID string, err error) {
	if in.UserID == 0 {
		in.UserID = defaultUserID
	}
	if in.Username == "" && in.UserID == defaultUserID {
		in.Username = defaultUsername
	}
	if in.FirstName == "" {
		in.FirstName = defaultFirstName
	}
	if in.ChatID == 0 {
		in.ChatID = in.UserID
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	chat := s.chats[in.ChatID]
	if chat == nil {
		return 0, "", fmt.Errorf("chat %d has no messages", in.ChatID)
	}
	var target *storedMessage
	if in.MessageID != 0 {
		target = chat.byID[in.MessageID]
		if target == nil || target.deleted {
			return 0, "", fmt.Errorf("message %d not found in chat %d", in.MessageID, in.ChatID)
		}
	} else {
		for i := len(chat.messages) - 1; i >= 0; i-- {
			m := chat.messages[i]
			if !m.deleted && m.msg.ReplyMarkup != nil && len(m.msg.ReplyMarkup.InlineKeyboard) > 0 {
				target = m
				break
			}
		}
		if target == nil {
			return 0, "", fmt.Errorf("chat %d has no message with an inline keyboard", in.ChatID)
		}
	}
	data := in.Data
	if data == "" {
		btn := target.button(in.Label)
		if btn == nil {
			return 0, "", fmt.Errorf("message %d has no button %q", target.msg.MessageID, in.Label)
		}
		data = btn.CallbackData
	}
	s.nextCbq++
	id := "cbq-" + strconv.Itoa(s.nextCbq)
	s.cbqChat[id] = in.ChatID
	upd := s.pushUpdateLocked(botapi.Update{CallbackQuery: &botapi.CallbackQuery{
		ID:           id,
		From:         botapi.User{ID: in.UserID, FirstName: in.FirstName, Username: in.Username},
		Message:      target.clone(),
		ChatInstance: strconv.FormatInt(in.ChatID, 10),
		Data:         data,
	}})
	return upd, id, nil
}

// DraftStop is a tap on the Stop button under a streamed draft. A zero
// DraftID stops the newest live draft that shows the button; a zero ChatID is
// the default user's private chat.
type DraftStop struct {
	ChatID  int64 `json:"chat_id,omitempty"`
	DraftID int64 `json:"draft_id,omitempty"`
}

// StopDraft presses Stop under a draft the bot streamed with can_stop and
// queues the stopped_message_generation update Telegram sends for it. The
// preview leaves the chat unless its latest revision asked for keep_on_stop.
func (s *Server) StopDraft(in DraftStop) (updateID int, err error) {
	if in.ChatID == 0 {
		in.ChatID = defaultUserID
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	target, err := s.draftToStopLocked(in)
	if err != nil {
		return 0, err
	}

	chat := s.chats[in.ChatID]
	if target.keepOnStop {
		target.canStop = false
	} else {
		delete(chat.drafts, target.id)
	}
	return s.pushUpdateLocked(botapi.Update{StoppedMessageGeneration: &botapi.MessageGenerationStopped{
		Chat:            chat.wire(),
		MessageThreadID: target.threadID,
		DraftID:         target.id,
	}}), nil
}

// draftToStopLocked finds the live draft a Stop press is for: the one
// in.DraftID names, else the newest one that shows the button.
func (s *Server) draftToStopLocked(in DraftStop) (*draft, error) {
	var drafts map[int64]*draft
	if chat := s.chats[in.ChatID]; chat != nil {
		chat.expireDraftsLocked(s.now())
		drafts = chat.drafts
	}

	if in.DraftID != 0 {
		d := drafts[in.DraftID]
		if d == nil {
			return nil, fmt.Errorf("draft %d not found in chat %d", in.DraftID, in.ChatID)
		}
		if !d.canStop {
			return nil, fmt.Errorf("draft %d in chat %d shows no Stop button", in.DraftID, in.ChatID)
		}
		return d, nil
	}

	var newest *draft
	for _, d := range drafts {
		if !d.canStop {
			continue
		}
		if newest == nil || d.updatedAt.After(newest.updatedAt) ||
			(d.updatedAt.Equal(newest.updatedAt) && d.id > newest.id) {
			newest = d
		}
	}
	if newest == nil {
		return nil, fmt.Errorf("chat %d has no draft with a Stop button", in.ChatID)
	}
	return newest, nil
}

// pushUpdateLocked numbers an update and queues it only if the subscription
// in force at creation includes its kind. Later polls cannot recover an
// excluded update or discard one that was already queued.
// Caller holds s.mu.
func (s *Server) pushUpdateLocked(u botapi.Update) int {
	u.UpdateID = s.nextUpdate
	s.nextUpdate++
	if !s.deliverableLocked(u) {
		return u.UpdateID
	}
	s.pending = append(s.pending, u)
	s.wakeLocked()
	return u.UpdateID
}

// wakeLocked releases every getUpdates request waiting for news. Caller
// holds s.mu.
func (s *Server) wakeLocked() {
	close(s.wake)
	s.wake = make(chan struct{})
}

// updateKind names an update the way allowed_updates does.
func updateKind(u botapi.Update) string {
	switch {
	case u.InlineQuery != nil:
		return "inline_query"
	case u.ChosenInlineResult != nil:
		return "chosen_inline_result"
	case u.CallbackQuery != nil:
		return "callback_query"
	case u.WidgetQuery != nil:
		return "widget_query"
	case u.SharedWidgetQuery != nil:
		return "shared_widget_query"
	case u.PreCheckoutQuery != nil:
		return "pre_checkout_query"
	case u.Poll != nil:
		return "poll"
	case u.PollAnswer != nil:
		return "poll_answer"
	case u.StoppedMessageGeneration != nil:
		return "stopped_message_generation"
	case u.MyChatMember != nil:
		return "my_chat_member"
	case u.ChatMember != nil:
		return "chat_member"
	case u.ChatJoinRequest != nil:
		return "chat_join_request"
	case u.MessageReaction != nil:
		return "message_reaction"
	case u.ChannelPost != nil:
		return "channel_post"
	case u.EditedMessage != nil:
		return "edited_message"
	default:
		return "message"
	}
}

// deliverableLocked reports whether the subscription in force includes an
// update. Caller holds s.mu.
func (s *Server) deliverableLocked(u botapi.Update) bool {
	if s.allowed == nil {
		return true
	}
	for _, k := range s.allowed {
		if k == updateKind(u) {
			return true
		}
	}
	return false
}

// takeUpdatesLocked confirms everything below offset and returns up to limit
// of what is left. A negative offset counts from the end of the queue, as on
// api.telegram.org: -1 keeps the newest update and forgets the rest.
// Subscription changes affect only new updates. Caller holds s.mu.
func (s *Server) takeUpdatesLocked(offset, limit int) []botapi.Update {
	if offset < 0 {
		if from := len(s.pending) + offset; from > 0 {
			offset = s.pending[from].UpdateID
		} else {
			offset = 0
		}
	}
	kept := s.pending[:0]
	for _, u := range s.pending {
		if u.UpdateID >= offset {
			kept = append(kept, u)
		}
	}
	for i := len(kept); i < len(s.pending); i++ {
		s.pending[i] = botapi.Update{}
	}
	s.pending = kept
	if limit <= 0 || limit > defaultPollLimit {
		limit = defaultPollLimit
	}
	n := min(len(s.pending), limit)
	out := make([]botapi.Update, n)
	copy(out, s.pending[:n])
	return out
}

// PendingUpdates counts the updates no poll has confirmed yet.
func (s *Server) PendingUpdates() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.pending)
}

// firstRune splits a string after its first character, so a name that does
// not start with an ASCII letter is capitalised without cutting a rune.
func firstRune(s string) (first, rest string) {
	for i := range s {
		if i > 0 {
			return s[:i], s[i:]
		}
	}
	return s, ""
}

// utf16Len is the length Telegram measures entities in.
func utf16Len(s string) int {
	return len(utf16.Encode([]rune(s)))
}

func itoa(n int) string { return strconv.Itoa(n) }
