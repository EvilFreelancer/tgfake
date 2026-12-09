package server

import (
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/EvilFreelancer/tgfake/pkg/botapi"
)

// chatState is one chat as the fake remembers it: who is in it, every
// message in order, the drafts being streamed and what the bot did around
// them.
type chatState struct {
	replyKeyboard  *botapi.ReplyKeyboardMarkup
	keyboardHidden bool
	keyboardMsgID  int // the message that installed replyKeyboard
	forceReply     *ForceReplyView
	id             int64
	typ            string
	title          string
	user           *botapi.User // the person on the other side of a private chat
	nextMsgID      int
	messages       []*storedMessage
	byID           map[int]*storedMessage
	drafts         map[int64]*draft
	lastTyped      time.Time
	callbacks      []CallbackAnswer
	info           map[string]any
	members        map[int64]map[string]any
	// pinned lists pinned message ids; selection uses message sending order.
	// pinsTouched marks that live pin state exists, so getChat stops
	// showing a configured pinned_message the bot never pinned.
	pinned      []int
	pinsTouched bool
}

// storedMessage is a message plus what the transcript view wants to know
// about it.
type storedMessage struct {
	replyKeyboard      *botapi.ReplyKeyboardMarkup
	removeKeyboard     *botapi.ReplyKeyboardRemove
	forceReply         *ForceReplyView
	msg                botapi.Message
	fromBot            bool
	parseMode          string
	edited             bool
	deleted            bool
	rich               bool
	file               *storedFile // the upload a photo or document message carries
	widgetAllowQueries bool
	widgetForward      bool
	// invoicePayload is the payload the bot gave sendInvoice. It is not part
	// of the wire Invoice object; the pre-checkout query and the payment
	// service message carry it back to the bot.
	invoicePayload string
}

type draft struct {
	id         int64
	threadID   int
	markdown   string
	updatedAt  time.Time
	revisions  int
	canStop    bool
	keepOnStop bool
}

// CallbackAnswer is one answerCallbackQuery the bot issued.
type CallbackAnswer struct {
	ID        string `json:"id"`
	Text      string `json:"text,omitempty"`
	ShowAlert bool   `json:"show_alert,omitempty"`
}

// ensureChatLocked returns the chat, creating it on first sight. A private
// chat created by the bot itself (a sendMessage to a chat nobody wrote from)
// has no user until somebody does. Caller holds s.mu.
func (s *Server) ensureChatLocked(id int64, typ, title string, user *botapi.User) *chatState {
	c := s.chats[id]
	if c == nil {
		if typ == "" {
			typ = "private"
			if id < 0 {
				typ = "group"
			}
		}
		c = &chatState{id: id, typ: typ, title: title, byID: map[int]*storedMessage{}, drafts: map[int64]*draft{}, members: map[int64]map[string]any{s.opts.BotID: userMember(s.botUser())}, info: map[string]any{}}
		s.chats[id] = c
	}
	if user != nil && c.typ == "private" {
		c.user = user
	}
	if user != nil && c.members[user.ID] == nil {
		c.members[user.ID] = userMember(user)
	}
	if title != "" && c.title == "" {
		c.title = title
	}
	return c
}

// wire is the Chat object messages of this chat carry.
func (c *chatState) wire() botapi.Chat {
	ch := botapi.Chat{ID: c.id, Type: c.typ}
	if c.typ == "private" {
		if c.user != nil {
			ch.FirstName = c.user.FirstName
			ch.Username = c.user.Username
		}
	} else {
		ch.Title = c.title
		ch.Username = stringOf(c.info["username"])
		// The Bot API serializes is_forum for a supergroup, the only type it
		// reads it for.
		if c.typ == "supergroup" {
			ch.IsForum = c.info["is_forum"] == true
		}
	}
	return ch
}

// placeInTopic marks a forum message with its explicit thread or, when omitted,
// the thread of the message it replies to.
func (c *chatState) placeInTopic(msg *botapi.Message, params url.Values) {
	thread := atoi(params.Get("message_thread_id"))
	if !params.Has("message_thread_id") && msg.ReplyToMessage != nil {
		thread = msg.ReplyToMessage.MessageThreadID
	}
	if thread <= 0 || c.typ != "supergroup" || c.info["is_forum"] != true {
		return
	}
	msg.MessageThreadID = thread
	msg.IsTopicMessage = true
}

// appendLocked numbers a message and stores it. Caller holds s.mu.
func (c *chatState) appendLocked(msg *botapi.Message, fromBot bool, parseMode string, rich bool) *storedMessage {
	c.nextMsgID++
	msg.MessageID = c.nextMsgID
	st := &storedMessage{msg: *msg, fromBot: fromBot, parseMode: parseMode, rich: rich}
	c.messages = append(c.messages, st)
	c.byID[msg.MessageID] = st
	return st
}

// clone returns a copy of the message as the wire carries it.
func (m *storedMessage) clone() *botapi.Message {
	out := m.msg
	out.From = copyPointer(m.msg.From)
	out.SenderChat = copyPointer(m.msg.SenderChat)
	out.Video, out.Animation, out.Audio, out.Voice, out.VideoNote = copyPointer(m.msg.Video), copyPointer(m.msg.Animation), copyPointer(m.msg.Audio), copyPointer(m.msg.Voice), copyPointer(m.msg.VideoNote)
	out.Location, out.Contact, out.Venue, out.WebAppData = copyPointer(m.msg.Location), copyPointer(m.msg.Contact), copyPointer(m.msg.Venue), copyPointer(m.msg.WebAppData)
	out.Dice = copyPointer(m.msg.Dice)
	out.Poll = snapshotPoll(m.msg.Poll)
	if out.Poll != nil && !out.Poll.IsClosed && out.ForwardOrigin != nil && out.Chat.Type != "private" {
		out.Poll.CorrectOptionID, out.Poll.CorrectOptionIDs = nil, nil
		out.Poll.Explanation = ""
	}
	out.ForumTopicCreated = copyPointer(m.msg.ForumTopicCreated)
	out.Widget = copyPointer(m.msg.Widget)
	out.ViaBot = copyPointer(m.msg.ViaBot)
	out.Invoice, out.SuccessfulPayment, out.RefundedPayment = copyPointer(m.msg.Invoice), copyPointer(m.msg.SuccessfulPayment), copyPointer(m.msg.RefundedPayment)
	out.ForwardOrigin = copyPointer(m.msg.ForwardOrigin)
	if out.ForwardOrigin != nil {
		out.ForwardOrigin.SenderUser = copyPointer(out.ForwardOrigin.SenderUser)
		out.ForwardOrigin.SenderChat = copyPointer(out.ForwardOrigin.SenderChat)
		out.ForwardOrigin.Chat = copyPointer(out.ForwardOrigin.Chat)
	}
	if m.msg.ReplyMarkup != nil {
		kb := &botapi.InlineKeyboardMarkup{InlineKeyboard: make([][]botapi.InlineKeyboardButton, len(m.msg.ReplyMarkup.InlineKeyboard))}
		for i, row := range m.msg.ReplyMarkup.InlineKeyboard {
			kb.InlineKeyboard[i] = append([]botapi.InlineKeyboardButton(nil), row...)
			for j := range kb.InlineKeyboard[i] {
				kb.InlineKeyboard[i][j].SwitchInlineQuery = copyPointer(kb.InlineKeyboard[i][j].SwitchInlineQuery)
				kb.InlineKeyboard[i][j].SwitchInlineQueryCurrentChat = copyPointer(kb.InlineKeyboard[i][j].SwitchInlineQueryCurrentChat)
				kb.InlineKeyboard[i][j].CopyText = copyPointer(kb.InlineKeyboard[i][j].CopyText)
				if app := kb.InlineKeyboard[i][j].WebApp; app != nil {
					copied := *app
					kb.InlineKeyboard[i][j].WebApp = &copied
				}
			}
		}
		out.ReplyMarkup = kb
	}
	if m.msg.ReplyToMessage != nil {
		q := *m.msg.ReplyToMessage
		q.ForumTopicCreated = copyPointer(q.ForumTopicCreated)
		out.ReplyToMessage = &q
	}
	if m.msg.PinnedMessage != nil {
		q := *m.msg.PinnedMessage
		out.PinnedMessage = &q
	}
	out.Entities = append([]botapi.MessageEntity(nil), m.msg.Entities...)
	out.CaptionEntities = append([]botapi.MessageEntity(nil), m.msg.CaptionEntities...)
	out.Photo = append([]botapi.PhotoSize(nil), m.msg.Photo...)
	if m.msg.Document != nil {
		d := *m.msg.Document
		out.Document = &d
	}
	return &out
}

func copyPointer[T any](value *T) *T {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

// quoted is the shape a message takes inside reply_to_message: the message
// itself without its own quote.
func (m *storedMessage) quoted() *botapi.Message {
	q := m.clone()
	q.ReplyToMessage = nil
	return q
}

// Resolve a pin service message's reference for this new reply only. The
// stored service message and already queued updates keep their snapshots.
func (c *chatState) replyQuoteLocked(m *storedMessage) *botapi.Message {
	q := m.quoted()
	if pin := q.PinnedMessage; pin != nil {
		q.PinnedMessage = nil
		if target := c.byID[pin.MessageID]; target != nil && !target.deleted {
			q.PinnedMessage = target.quoted()
		}
	}
	return q
}

// button finds a keyboard button by its visible text, ignoring the check
// mark a bot puts in front of the current choice.
func (m *storedMessage) button(label string) *botapi.InlineKeyboardButton {
	if m.msg.ReplyMarkup == nil {
		return nil
	}
	want := strings.TrimPrefix(strings.TrimSpace(label), "✓ ")
	for _, row := range m.msg.ReplyMarkup.InlineKeyboard {
		for i := range row {
			if strings.TrimPrefix(row[i].Text, "✓ ") == want {
				return &row[i]
			}
		}
	}
	return nil
}

// ChatView is a chat as the simulation API and the page show it.
type ChatView struct {
	ReplyKeyboard  *botapi.ReplyKeyboardMarkup `json:"reply_keyboard,omitempty"`
	KeyboardHidden bool                        `json:"keyboard_hidden,omitempty"`
	ForceReply     *ForceReplyView             `json:"force_reply,omitempty"`
	ChatID         int64                       `json:"chat_id"`
	Type           string                      `json:"type"`
	Title          string                      `json:"title,omitempty"`
	Typing         bool                        `json:"typing"`
	Messages       []MessageView               `json:"messages"`
	Drafts         []DraftView                 `json:"drafts"`
	Callbacks      []CallbackAnswer            `json:"callbacks"`
	// MenuButton is the menu button the chat shows: its own, else the bot's.
	MenuButton *botapi.MenuButton `json:"menu_button,omitempty"`
}

// FindButton looks a button up by its visible text, the way a person finds
// it: the newest message that still shows it wins, and the check mark the
// bot puts in front of the current choice is ignored. It returns the
// message carrying the keyboard and the button's callback_data.
func (v ChatView) FindButton(label string) (messageID int, data string, ok bool) {
	want := strings.TrimPrefix(strings.TrimSpace(label), "✓ ")
	for i := len(v.Messages) - 1; i >= 0; i-- {
		m := v.Messages[i]
		if m.Deleted {
			continue
		}
		for _, row := range m.Keyboard {
			for _, b := range row {
				if strings.TrimPrefix(b.Text, "✓ ") == want {
					return m.MessageID, b.CallbackData, true
				}
			}
		}
	}
	return 0, "", false
}

// MessageView is one message of a ChatView.
type MessageView struct {
	ReplyKeyboard         *botapi.ReplyKeyboardMarkup     `json:"reply_keyboard,omitempty"`
	RemoveKeyboard        *botapi.ReplyKeyboardRemove     `json:"remove_keyboard,omitempty"`
	ForceReply            *ForceReplyView                 `json:"force_reply,omitempty"`
	MessageID             int                             `json:"message_id"`
	From                  string                          `json:"from"` // "bot" or "user"
	Username              string                          `json:"username,omitempty"`
	Text                  string                          `json:"text"`
	Caption               string                          `json:"caption,omitempty"`
	Entities              []botapi.MessageEntity          `json:"entities,omitempty"`
	CaptionEntities       []botapi.MessageEntity          `json:"caption_entities,omitempty"`
	Photo                 *FileView                       `json:"photo,omitempty"`
	Document              *FileView                       `json:"document,omitempty"`
	Video                 *FileView                       `json:"video,omitempty"`
	Audio                 *FileView                       `json:"audio,omitempty"`
	Voice                 *FileView                       `json:"voice,omitempty"`
	Animation             *FileView                       `json:"animation,omitempty"`
	VideoNote             *FileView                       `json:"video_note,omitempty"`
	Widget                *botapi.Widget                  `json:"widget,omitempty"`
	WidgetAllowQueries    bool                            `json:"widget_allow_queries,omitempty"`
	WidgetForward         bool                            `json:"widget_forward,omitempty"`
	ShowCaptionAboveMedia bool                            `json:"show_caption_above_media,omitempty"`
	Location              *botapi.Location                `json:"location,omitempty"`
	Venue                 *botapi.Venue                   `json:"venue,omitempty"`
	Contact               *botapi.Contact                 `json:"contact,omitempty"`
	Dice                  *botapi.Dice                    `json:"dice,omitempty"`
	Poll                  *botapi.Poll                    `json:"poll,omitempty"`
	WebAppData            *botapi.WebAppData              `json:"web_app_data,omitempty"`
	Invoice               *botapi.Invoice                 `json:"invoice,omitempty"`
	SuccessfulPayment     *botapi.SuccessfulPayment       `json:"successful_payment,omitempty"`
	RefundedPayment       *botapi.RefundedPayment         `json:"refunded_payment,omitempty"`
	MediaGroupID          string                          `json:"media_group_id,omitempty"`
	NewChatTitle          string                          `json:"new_chat_title,omitempty"`
	ForwardOrigin         *botapi.MessageOrigin           `json:"forward_origin,omitempty"`
	HasProtectedContent   bool                            `json:"has_protected_content,omitempty"`
	ParseMode             string                          `json:"parse_mode,omitempty"`
	ReplyToMessageID      int                             `json:"reply_to_message_id,omitempty"`
	PinnedMessageID       int                             `json:"pinned_message_id,omitempty"`
	ForumTopicCreated     *botapi.ForumTopicCreated       `json:"forum_topic_created,omitempty"`
	MessageThreadID       int                             `json:"message_thread_id,omitempty"`
	IsTopicMessage        bool                            `json:"is_topic_message,omitempty"`
	Edited                bool                            `json:"edited"`
	Deleted               bool                            `json:"deleted"`
	Rich                  bool                            `json:"rich"`
	Keyboard              [][]botapi.InlineKeyboardButton `json:"keyboard,omitempty"`
}

// FileView is the photo or document of a MessageView.
type FileView struct {
	FileID   string `json:"file_id"`
	Name     string `json:"name"`
	MimeType string `json:"mime_type,omitempty"`
	Size     int    `json:"size"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	Duration int    `json:"duration,omitempty"`
	Length   int    `json:"length,omitempty"`
}

// DraftView is one rich-message draft of a ChatView: Telegram shows only the
// latest revision, so does the fake, with a count of how many it received.
type DraftView struct {
	DraftID    int64     `json:"draft_id"`
	Markdown   string    `json:"markdown"`
	UpdatedAt  time.Time `json:"updated_at"`
	Revisions  int       `json:"revisions"`
	CanStop    bool      `json:"can_stop,omitempty"`
	KeepOnStop bool      `json:"keep_on_stop,omitempty"`
}

// typingWindow is how long Telegram shows "typing…" after one chat action.
const typingWindow = 5 * time.Second

// draftLifetime is renewed by every successful sendRichMessageDraft revision.
const draftLifetime = 30 * time.Second

// expireDraftsLocked removes previews whose last revision expired. Reads and
// writes both prune, so an active chat does not accumulate obsolete drafts.
// Caller holds s.mu.
func (c *chatState) expireDraftsLocked(now time.Time) {
	for id, d := range c.drafts {
		if !now.Before(d.updatedAt.Add(draftLifetime)) {
			delete(c.drafts, id)
		}
	}
}

// Chat returns the transcript of a chat; an unknown chat is an empty one.
func (s *Server) Chat(id int64) ChatView {
	s.mu.Lock()
	defer s.mu.Unlock()
	menu := s.menuButtonLocked(id)
	c := s.chats[id]
	if c == nil {
		return ChatView{ChatID: id, Type: s.chatTypeLocked(id), Messages: []MessageView{}, Drafts: []DraftView{}, Callbacks: []CallbackAnswer{}, MenuButton: &menu}
	}
	v := c.view(s.now())
	v.MenuButton = &menu
	return v
}

func (c *chatState) view(now time.Time) ChatView {
	c.expireDraftsLocked(now)
	v := ChatView{
		ReplyKeyboard:  cloneReplyKeyboard(c.replyKeyboard),
		KeyboardHidden: c.keyboardHidden,
		ForceReply:     copyPointer(c.forceReply),
		ChatID:         c.id,
		Type:           c.typ,
		Title:          c.title,
		Typing:         !c.lastTyped.IsZero() && now.Sub(c.lastTyped) < typingWindow,
		Messages:       make([]MessageView, 0, len(c.messages)),
		Drafts:         make([]DraftView, 0, len(c.drafts)),
		Callbacks:      append([]CallbackAnswer{}, c.callbacks...),
	}
	for _, m := range c.messages {
		mv := MessageView{
			ReplyKeyboard:         cloneReplyKeyboard(m.replyKeyboard),
			RemoveKeyboard:        copyPointer(m.removeKeyboard),
			ForceReply:            copyPointer(m.forceReply),
			MessageID:             m.msg.MessageID,
			From:                  "user",
			Text:                  m.msg.Text,
			Caption:               m.msg.Caption,
			Entities:              append([]botapi.MessageEntity(nil), m.msg.Entities...),
			CaptionEntities:       append([]botapi.MessageEntity(nil), m.msg.CaptionEntities...),
			ParseMode:             m.parseMode,
			Edited:                m.edited,
			Deleted:               m.deleted,
			Rich:                  m.rich,
			WidgetAllowQueries:    m.widgetAllowQueries,
			WidgetForward:         m.widgetForward,
			ShowCaptionAboveMedia: m.msg.ShowCaptionAboveMedia,
		}
		wire := m.clone()
		mv.ForumTopicCreated = wire.ForumTopicCreated
		mv.Widget = wire.Widget
		mv.Location, mv.Contact, mv.Venue, mv.WebAppData, mv.MediaGroupID, mv.ForwardOrigin = wire.Location, wire.Contact, wire.Venue, wire.WebAppData, wire.MediaGroupID, wire.ForwardOrigin
		mv.Dice = wire.Dice
		mv.Poll = wire.Poll
		mv.NewChatTitle = wire.NewChatTitle
		mv.HasProtectedContent = wire.HasProtectedContent
		mv.MessageThreadID, mv.IsTopicMessage = wire.MessageThreadID, wire.IsTopicMessage
		mv.Invoice, mv.SuccessfulPayment, mv.RefundedPayment = wire.Invoice, wire.SuccessfulPayment, wire.RefundedPayment
		if m.fromBot {
			mv.From = "bot"
		} else if m.msg.From != nil {
			mv.Username = m.msg.From.Username
		}
		if m.msg.ReplyToMessage != nil {
			mv.ReplyToMessageID = m.msg.ReplyToMessage.MessageID
		}
		if wire.PinnedMessage != nil {
			mv.PinnedMessageID = wire.PinnedMessage.MessageID
		}
		if m.msg.ReplyMarkup != nil {
			mv.Keyboard = m.clone().ReplyMarkup.InlineKeyboard
		}
		if m.file != nil {
			fv := &FileView{
				FileID:   m.file.id,
				Name:     m.file.name,
				MimeType: m.file.mimeType,
				Size:     len(m.file.data),
				Width:    m.file.width,
				Height:   m.file.height,
				Duration: m.file.duration, Length: m.file.length,
			}
			if len(m.msg.Photo) > 0 {
				mv.Photo = fv
			}
			if m.msg.Document != nil {
				mv.Document = fv
			}
			switch m.file.kind {
			case "video":
				mv.Video = fv
			case "animation":
				mv.Animation = fv
			case "audio":
				mv.Audio = fv
			case "voice":
				mv.Voice = fv
			case "video_note":
				mv.VideoNote = fv
			}
		}
		v.Messages = append(v.Messages, mv)
	}
	for _, d := range c.drafts {
		v.Drafts = append(v.Drafts, DraftView{
			DraftID:    d.id,
			Markdown:   d.markdown,
			UpdatedAt:  d.updatedAt,
			Revisions:  d.revisions,
			CanStop:    d.canStop,
			KeepOnStop: d.keepOnStop,
		})
	}
	sort.Slice(v.Drafts, func(i, j int) bool { return v.Drafts[i].DraftID < v.Drafts[j].DraftID })
	return v
}

// ChatSummary is one row of the chat list.
type ChatSummary struct {
	ChatID   int64  `json:"chat_id"`
	Type     string `json:"type"`
	Title    string `json:"title,omitempty"`
	Messages int    `json:"messages"`
}

// Chats lists the chats the fake knows, by id.
func (s *Server) Chats() []ChatSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ChatSummary, 0, len(s.chats))
	for _, c := range s.chats {
		title := c.title
		if c.typ == "private" && c.user != nil {
			title = "@" + c.user.Username
		}
		out = append(out, ChatSummary{ChatID: c.id, Type: c.typ, Title: title, Messages: len(c.messages)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ChatID < out[j].ChatID })
	return out
}

// Text renders a chat as plain lines, one per message, keyboards and drafts
// indented under the message they belong to: what a shell script greps.
func (v ChatView) Text() string {
	var sb strings.Builder
	for _, m := range v.Messages {
		if m.Deleted {
			continue
		}
		who := m.From
		if m.From == "user" && m.Username != "" {
			who = m.Username
		}
		sb.WriteString("[" + itoa(m.MessageID) + "] " + who + ": ")
		switch {
		case m.Video != nil || m.Animation != nil || m.Audio != nil || m.Voice != nil || m.VideoNote != nil:
			kind := "video"
			file := m.Video
			if m.Animation != nil {
				kind, file = "animation", m.Animation
			}
			if m.Audio != nil {
				kind, file = "audio", m.Audio
			}
			if m.Voice != nil {
				kind, file = "voice", m.Voice
			}
			if m.VideoNote != nil {
				kind, file = "video_note", m.VideoNote
			}
			sb.WriteString("[" + kind + " " + file.Name + "]")
			if m.Caption != "" {
				sb.WriteString(" " + strings.ReplaceAll(m.Caption, "\n", "\n    "))
			}
		case m.Widget != nil:
			label := "[widget]"
			if m.Widget.ID != "" {
				label = "[widget shared " + m.Widget.ID + "]"
			}
			sb.WriteString(label)
			if m.Caption != "" {
				sb.WriteString(" " + strings.ReplaceAll(m.Caption, "\n", "\n    "))
			}
		case m.Venue != nil:
			sb.WriteString("[venue " + m.Venue.Title + "] " + m.Venue.Address)
		case m.Location != nil:
			sb.WriteString("[location " + formatCoordinate(m.Location.Latitude) + ", " + formatCoordinate(m.Location.Longitude) + "]")
		case m.Contact != nil:
			sb.WriteString("[contact " + m.Contact.FirstName + "] " + m.Contact.PhoneNumber)
		case m.Dice != nil:
			sb.WriteString("[dice " + m.Dice.Emoji + " " + itoa(m.Dice.Value) + "]")
		case m.Poll != nil:
			sb.WriteString("[poll] " + m.Poll.Question + " (" + itoa(m.Poll.TotalVoterCount) + " voters)")
		case m.WebAppData != nil:
			sb.WriteString("[web_app_data " + m.WebAppData.ButtonText + "] " + m.WebAppData.Data)
		case m.PinnedMessageID != 0:
			sb.WriteString("[pinned #" + itoa(m.PinnedMessageID) + "]")
		case m.NewChatTitle != "":
			sb.WriteString("[chat title changed: " + m.NewChatTitle + "]")
		case m.ForumTopicCreated != nil:
			sb.WriteString("[topic created: " + m.ForumTopicCreated.Name + "]")
		case m.SuccessfulPayment != nil:
			sb.WriteString("[payment " + itoa(int(m.SuccessfulPayment.TotalAmount)) + " " + m.SuccessfulPayment.Currency + "] " + m.SuccessfulPayment.InvoicePayload)
		case m.RefundedPayment != nil:
			sb.WriteString("[refund " + itoa(int(m.RefundedPayment.TotalAmount)) + " " + m.RefundedPayment.Currency + "] " + m.RefundedPayment.InvoicePayload)
		case m.Invoice != nil:
			sb.WriteString("[invoice " + m.Invoice.Title + " " + itoa(int(m.Invoice.TotalAmount)) + " " + m.Invoice.Currency + "] " + m.Invoice.Description)
		case m.Photo != nil:
			sb.WriteString("[photo " + m.Photo.Name + " " + itoa(m.Photo.Width) + "x" + itoa(m.Photo.Height) + "]")
			if m.Caption != "" {
				sb.WriteString(" " + strings.ReplaceAll(m.Caption, "\n", "\n    "))
			}
		case m.Document != nil:
			sb.WriteString("[document " + m.Document.Name + "]")
			if m.Caption != "" {
				sb.WriteString(" " + strings.ReplaceAll(m.Caption, "\n", "\n    "))
			}
		default:
			sb.WriteString(strings.ReplaceAll(m.Text, "\n", "\n    "))
		}
		sb.WriteString("\n")
		for _, row := range m.Keyboard {
			sb.WriteString("   ")
			for _, b := range row {
				sb.WriteString(" [" + b.Text + "]")
			}
			sb.WriteString("\n")
		}
	}
	if v.ReplyKeyboard != nil {
		sb.WriteString("reply keyboard:\n")
		for _, row := range v.ReplyKeyboard.Keyboard {
			for _, b := range row {
				sb.WriteString(" [" + b.Text + "]")
			}
			sb.WriteString("\n")
		}
	}
	if v.ForceReply != nil {
		sb.WriteString("force reply to #" + itoa(v.ForceReply.MessageID) + "\n")
	}
	for _, d := range v.Drafts {
		sb.WriteString("draft " + itoa(int(d.DraftID)) + " (rev " + itoa(d.Revisions) + "): " + strings.ReplaceAll(d.Markdown, "\n", "\n    ") + "\n")
		if d.CanStop {
			sb.WriteString("    [Stop]\n")
		}
	}
	if v.Typing {
		sb.WriteString("typing…\n")
	}
	return sb.String()
}
