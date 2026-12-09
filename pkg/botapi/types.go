// Package botapi holds the wire shapes of the Telegram Bot API objects the
// tgfake server sends and reads. They are written here rather than borrowed
// from a Telegram library so that the server stays free of the library's
// opinions and dependencies: any client that speaks the Bot API can point at
// it, and a test can decode what the server answers with these types.
package botapi

// User mirrors the Bot API User object.
type User struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name,omitempty"`
	Username  string `json:"username,omitempty"`
}

// Chat mirrors the Bot API Chat object: type is private, group, supergroup
// or channel.
type Chat struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	Title     string `json:"title,omitempty"`
	FirstName string `json:"first_name,omitempty"`
	Username  string `json:"username,omitempty"`
	// IsForum says a supergroup has topics enabled, as the Bot API answers
	// for one.
	IsForum bool `json:"is_forum,omitempty"`
}

// MessageEntity marks a span of a message: a bot_command at offset 0 is what
// makes a text a command for every Bot API library.
type MessageEntity struct {
	Type          string `json:"type"`
	Offset        int    `json:"offset"`
	Length        int    `json:"length"`
	URL           string `json:"url,omitempty"`
	Language      string `json:"language,omitempty"`
	User          *User  `json:"user,omitempty"`
	CustomEmojiID string `json:"custom_emoji_id,omitempty"`
}

// InlineKeyboardButton is one button of an inline keyboard: exactly one of
// CallbackData, URL and WebApp says what a tap does.
type InlineKeyboardButton struct {
	Text                         string          `json:"text"`
	CallbackData                 string          `json:"callback_data,omitempty"`
	URL                          string          `json:"url,omitempty"`
	WebApp                       *WebAppInfo     `json:"web_app,omitempty"`
	SwitchInlineQuery            *string         `json:"switch_inline_query,omitempty"`
	SwitchInlineQueryCurrentChat *string         `json:"switch_inline_query_current_chat,omitempty"`
	CopyText                     *CopyTextButton `json:"copy_text,omitempty"`
	// Pay is the "Pay" button of an invoice keyboard; Telegram allows it
	// there only, and the first button of an invoice keyboard must be one.
	Pay bool `json:"pay,omitempty"`
}

// CopyTextButton copies text to the clipboard.
type CopyTextButton struct {
	Text string `json:"text"`
}

// WebAppInfo names the Mini App a button or the menu button opens.
type WebAppInfo struct {
	URL string `json:"url"`
}

// MenuButton mirrors the Bot API MenuButton: "commands" (the list of the
// bot's commands, what a bot that set nothing shows), "web_app" (a button
// that opens a Mini App) or "default" (no value of its own: the chat follows
// the bot's button, and the bot's button goes back to commands).
type MenuButton struct {
	Type   string      `json:"type"`
	Text   string      `json:"text,omitempty"`
	WebApp *WebAppInfo `json:"web_app,omitempty"`
}

// InlineKeyboardMarkup is the reply_markup a bot attaches to its menus.
type InlineKeyboardMarkup struct {
	InlineKeyboard [][]InlineKeyboardButton `json:"inline_keyboard"`
}

// PhotoSize is one size of a photo a message carries.
type PhotoSize struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	FileSize     int    `json:"file_size,omitempty"`
}

// Document is a file a message carries as a document.
type Document struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	FileName     string `json:"file_name,omitempty"`
	MimeType     string `json:"mime_type,omitempty"`
	FileSize     int    `json:"file_size,omitempty"`
}

// File is the result of getFile; FilePath is relative to /file/bot<token>/.
type File struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	FileSize     int    `json:"file_size,omitempty"`
	FilePath     string `json:"file_path,omitempty"`
}

// Video is a video or animation, with the metadata supplied by the sender.
type Video struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	Duration     int    `json:"duration"`
	FileName     string `json:"file_name,omitempty"`
	MimeType     string `json:"mime_type,omitempty"`
	FileSize     int    `json:"file_size,omitempty"`
}

// Audio is an audio track or voice message.
type Audio struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Duration     int    `json:"duration"`
	Performer    string `json:"performer,omitempty"`
	Title        string `json:"title,omitempty"`
	FileName     string `json:"file_name,omitempty"`
	MimeType     string `json:"mime_type,omitempty"`
	FileSize     int    `json:"file_size,omitempty"`
}

// VideoNote is a round video message.
type VideoNote struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Length       int    `json:"length"`
	Duration     int    `json:"duration"`
	FileSize     int    `json:"file_size,omitempty"`
}

type Sticker struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Type         string `json:"type"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	IsAnimated   bool   `json:"is_animated"`
	IsVideo      bool   `json:"is_video"`
	Emoji        string `json:"emoji,omitempty"`
}

// Dice is an animated emoji that lands on a random value: a die, darts, a
// bowling ball, a basketball or football shot, or a slot machine.
type Dice struct {
	Emoji string `json:"emoji"`
	Value int    `json:"value"`
}

// Location is a point on the map.
type Location struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// Contact is a person's phone number and name.
type Contact struct {
	PhoneNumber string `json:"phone_number"`
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name,omitempty"`
	UserID      int64  `json:"user_id,omitempty"`
	VCard       string `json:"vcard,omitempty"`
}

// Venue is a named location.
type Venue struct {
	Location        Location `json:"location"`
	Title           string   `json:"title"`
	Address         string   `json:"address"`
	FoursquareID    string   `json:"foursquare_id,omitempty"`
	FoursquareType  string   `json:"foursquare_type,omitempty"`
	GooglePlaceID   string   `json:"google_place_id,omitempty"`
	GooglePlaceType string   `json:"google_place_type,omitempty"`
}

// WebAppData is data a keyboard Mini App sends to the bot.
type WebAppData struct {
	Data       string `json:"data"`
	ButtonText string `json:"button_text"`
}

// InlineQuery is a user's request to an inline bot.
type InlineQuery struct {
	ID       string    `json:"id"`
	From     User      `json:"from"`
	Query    string    `json:"query"`
	Offset   string    `json:"offset"`
	ChatType string    `json:"chat_type,omitempty"`
	Location *Location `json:"location,omitempty"`
}

// ChosenInlineResult is a result selected by the user.
type ChosenInlineResult struct {
	ResultID        string `json:"result_id"`
	From            User   `json:"from"`
	Query           string `json:"query"`
	InlineMessageID string `json:"inline_message_id,omitempty"`
}

// SentWebAppMessage identifies an inline message sent by a Mini App.
type SentWebAppMessage struct {
	InlineMessageID string `json:"inline_message_id,omitempty"`
}

// PreparedInlineMessage is a stored Mini App message with an expiration date.
type PreparedInlineMessage struct {
	ID             string `json:"id"`
	ExpirationDate int64  `json:"expiration_date"`
}

// MessageID identifies a copied message.
type MessageID struct {
	MessageID int `json:"message_id"`
}

// ChatFullInfo and ChatMember carry the Telegram fields configured by a test.
// Their variants have different sets of optional and required properties.
type ChatFullInfo map[string]any
type ChatMember map[string]any

// UserProfilePhotos is the result of getUserProfilePhotos.
type UserProfilePhotos struct {
	TotalCount int           `json:"total_count"`
	Photos     [][]PhotoSize `json:"photos"`
}

// LabeledPrice is one component of an invoice's final price. Amount is in the
// smallest units of the currency, an integer as Telegram reads it.
type LabeledPrice struct {
	Label  string `json:"label"`
	Amount int64  `json:"amount"`
}

// Invoice is the invoice a message carries. TotalAmount is the sum of the
// prices the bot sent it with.
type Invoice struct {
	Title          string `json:"title"`
	Description    string `json:"description"`
	StartParameter string `json:"start_parameter"`
	Currency       string `json:"currency"`
	TotalAmount    int64  `json:"total_amount"`
}

// SuccessfulPayment is the charge a service message reports as taken.
type SuccessfulPayment struct {
	Currency                   string `json:"currency"`
	TotalAmount                int64  `json:"total_amount"`
	InvoicePayload             string `json:"invoice_payload"`
	SubscriptionExpirationDate int64  `json:"subscription_expiration_date,omitempty"`
	IsRecurring                bool   `json:"is_recurring,omitempty"`
	IsFirstRecurring           bool   `json:"is_first_recurring,omitempty"`
	ShippingOptionID           string `json:"shipping_option_id,omitempty"`
	TelegramPaymentChargeID    string `json:"telegram_payment_charge_id"`
	ProviderPaymentChargeID    string `json:"provider_payment_charge_id"`
}

// RefundedPayment is the charge a service message reports as returned.
type RefundedPayment struct {
	Currency                string `json:"currency"`
	TotalAmount             int64  `json:"total_amount"`
	InvoicePayload          string `json:"invoice_payload"`
	TelegramPaymentChargeID string `json:"telegram_payment_charge_id"`
	ProviderPaymentChargeID string `json:"provider_payment_charge_id,omitempty"`
}

// PreCheckoutQuery is what the person's tap on Pay delivers to the bot before
// the charge is taken. The bot answers it with answerPreCheckoutQuery.
type PreCheckoutQuery struct {
	ID               string `json:"id"`
	From             User   `json:"from"`
	Currency         string `json:"currency"`
	TotalAmount      int64  `json:"total_amount"`
	InvoicePayload   string `json:"invoice_payload"`
	ShippingOptionID string `json:"shipping_option_id,omitempty"`
}

// MessageOrigin describes the original sender of a forwarded message.
type MessageOrigin struct {
	Type           string `json:"type"`
	Date           int64  `json:"date"`
	SenderUser     *User  `json:"sender_user,omitempty"`
	SenderChat     *Chat  `json:"sender_chat,omitempty"`
	Chat           *Chat  `json:"chat,omitempty"`
	MessageID      int    `json:"message_id,omitempty"`
	SenderUserName string `json:"sender_user_name,omitempty"`
}

// Widget is an HTML widget carried by a message. ID is present only for a
// shared widget; the two data fields are opaque UTF-8 text, usually JSON.
type Widget struct {
	ID         string `json:"id,omitempty"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	HTML       string `json:"html"`
	PublicData string `json:"public_data,omitempty"`
	ChatData   string `json:"chat_data,omitempty"`
}

// WidgetQueryTypeData identifies an ordinary data request from a widget.
// Wallet signing and transaction query variants are not modelled.
type WidgetQueryType struct {
	Type string `json:"type"`
}

// WidgetQuery is a request from a widget in an original bot or inline message.
type WidgetQuery struct {
	ID              string          `json:"id"`
	From            User            `json:"from"`
	Chat            *Chat           `json:"chat,omitempty"`
	MessageID       int             `json:"message_id,omitempty"`
	InlineMessageID string          `json:"inline_message_id,omitempty"`
	ChatInstance    string          `json:"chat_instance"`
	ChatType        string          `json:"chat_type,omitempty"`
	Type            WidgetQueryType `json:"type"`
	Data            string          `json:"data"`
	WidgetID        string          `json:"widget_id,omitempty"`
}

// SharedWidgetQuery is a request from a forwarded shared widget. Telegram
// deliberately gives the bot no location of the forward.
type SharedWidgetQuery struct {
	ID       string          `json:"id"`
	From     User            `json:"from"`
	Type     WidgetQueryType `json:"type"`
	Data     string          `json:"data"`
	WidgetID string          `json:"widget_id"`
}

// ForumTopic identifies a topic returned by createForumTopic.
type ForumTopic struct {
	MessageThreadID   int    `json:"message_thread_id"`
	Name              string `json:"name"`
	IconColor         int    `json:"icon_color"`
	IconCustomEmojiID string `json:"icon_custom_emoji_id,omitempty"`
}

// ForumTopicCreated is the service payload at the start of a topic.
type ForumTopicCreated struct {
	Name              string `json:"name"`
	IconColor         int    `json:"icon_color"`
	IconCustomEmojiID string `json:"icon_custom_emoji_id,omitempty"`
}

// Message mirrors the subset of the Bot API Message object a bot reads
// and writes.
type Message struct {
	MessageID             int                   `json:"message_id"`
	From                  *User                 `json:"from,omitempty"`
	SenderChat            *Chat                 `json:"sender_chat,omitempty"`
	Chat                  Chat                  `json:"chat"`
	Date                  int64                 `json:"date"`
	ForumTopicCreated     *ForumTopicCreated    `json:"forum_topic_created,omitempty"`
	MessageThreadID       int                   `json:"message_thread_id,omitempty"`
	IsTopicMessage        bool                  `json:"is_topic_message,omitempty"`
	EditDate              int64                 `json:"edit_date,omitempty"`
	Text                  string                `json:"text,omitempty"`
	Caption               string                `json:"caption,omitempty"`
	Photo                 []PhotoSize           `json:"photo,omitempty"`
	Document              *Document             `json:"document,omitempty"`
	Video                 *Video                `json:"video,omitempty"`
	Animation             *Video                `json:"animation,omitempty"`
	Audio                 *Audio                `json:"audio,omitempty"`
	Voice                 *Audio                `json:"voice,omitempty"`
	VideoNote             *VideoNote            `json:"video_note,omitempty"`
	Widget                *Widget               `json:"widget,omitempty"`
	Sticker               *Sticker              `json:"sticker,omitempty"`
	Dice                  *Dice                 `json:"dice,omitempty"`
	Poll                  *Poll                 `json:"poll,omitempty"`
	Location              *Location             `json:"location,omitempty"`
	Contact               *Contact              `json:"contact,omitempty"`
	Venue                 *Venue                `json:"venue,omitempty"`
	WebAppData            *WebAppData           `json:"web_app_data,omitempty"`
	Invoice               *Invoice              `json:"invoice,omitempty"`
	SuccessfulPayment     *SuccessfulPayment    `json:"successful_payment,omitempty"`
	RefundedPayment       *RefundedPayment      `json:"refunded_payment,omitempty"`
	MediaGroupID          string                `json:"media_group_id,omitempty"`
	ForwardOrigin         *MessageOrigin        `json:"forward_origin,omitempty"`
	ViaBot                *User                 `json:"via_bot,omitempty"`
	HasProtectedContent   bool                  `json:"has_protected_content,omitempty"`
	IsAutomaticForward    bool                  `json:"is_automatic_forward,omitempty"`
	ShowCaptionAboveMedia bool                  `json:"show_caption_above_media,omitempty"`
	Entities              []MessageEntity       `json:"entities,omitempty"`
	CaptionEntities       []MessageEntity       `json:"caption_entities,omitempty"`
	ReplyToMessage        *Message              `json:"reply_to_message,omitempty"`
	PinnedMessage         *Message              `json:"pinned_message,omitempty"`
	ReplyMarkup           *InlineKeyboardMarkup `json:"reply_markup,omitempty"`
	NewChatMembers        []User                `json:"new_chat_members,omitempty"`
	LeftChatMember        *User                 `json:"left_chat_member,omitempty"`
	NewChatTitle          string                `json:"new_chat_title,omitempty"`
	MigrateToChatID       int64                 `json:"migrate_to_chat_id,omitempty"`
	MigrateFromChatID     int64                 `json:"migrate_from_chat_id,omitempty"`
}

type ChatMemberUpdated struct {
	Chat          Chat           `json:"chat"`
	From          User           `json:"from"`
	Date          int64          `json:"date"`
	OldChatMember ChatMember     `json:"old_chat_member"`
	NewChatMember ChatMember     `json:"new_chat_member"`
	InviteLink    map[string]any `json:"invite_link,omitempty"`
}

type ChatJoinRequest struct {
	Chat       Chat           `json:"chat"`
	From       User           `json:"from"`
	UserChatID int64          `json:"user_chat_id"`
	Date       int64          `json:"date"`
	Bio        string         `json:"bio,omitempty"`
	InviteLink map[string]any `json:"invite_link,omitempty"`
}

type MessageReactionUpdated struct {
	Chat        Chat             `json:"chat"`
	MessageID   int              `json:"message_id"`
	User        *User            `json:"user,omitempty"`
	ActorChat   *Chat            `json:"actor_chat,omitempty"`
	Date        int64            `json:"date"`
	OldReaction []map[string]any `json:"old_reaction"`
	NewReaction []map[string]any `json:"new_reaction"`
}

// CallbackQuery is what a tap on an inline button delivers.
type CallbackQuery struct {
	ID           string   `json:"id"`
	From         User     `json:"from"`
	Message      *Message `json:"message,omitempty"`
	ChatInstance string   `json:"chat_instance"`
	Data         string   `json:"data,omitempty"`
}

// MessageGenerationStopped is what a tap on the Stop button of a streamed
// draft delivers (Bot API 10.3): the chat, the topic and the draft. It names
// no user; the chat is the person's private chat.
type MessageGenerationStopped struct {
	Chat            Chat  `json:"chat"`
	MessageThreadID int   `json:"message_thread_id,omitempty"`
	DraftID         int64 `json:"draft_id"`
}

// Update is one item of a getUpdates answer. The fake produces messages,
// callback/inline/widget queries, pre-checkout queries, inline choices and
// stopped drafts.
type Update struct {
	UpdateID                 int                       `json:"update_id"`
	Message                  *Message                  `json:"message,omitempty"`
	ChannelPost              *Message                  `json:"channel_post,omitempty"`
	EditedMessage            *Message                  `json:"edited_message,omitempty"`
	CallbackQuery            *CallbackQuery            `json:"callback_query,omitempty"`
	WidgetQuery              *WidgetQuery              `json:"widget_query,omitempty"`
	SharedWidgetQuery        *SharedWidgetQuery        `json:"shared_widget_query,omitempty"`
	PreCheckoutQuery         *PreCheckoutQuery         `json:"pre_checkout_query,omitempty"`
	Poll                     *Poll                     `json:"poll,omitempty"`
	PollAnswer               *PollAnswer               `json:"poll_answer,omitempty"`
	StoppedMessageGeneration *MessageGenerationStopped `json:"stopped_message_generation,omitempty"`
	InlineQuery              *InlineQuery              `json:"inline_query,omitempty"`
	ChosenInlineResult       *ChosenInlineResult       `json:"chosen_inline_result,omitempty"`
	ChatMember               *ChatMemberUpdated        `json:"chat_member,omitempty"`
	MyChatMember             *ChatMemberUpdated        `json:"my_chat_member,omitempty"`
	ChatJoinRequest          *ChatJoinRequest          `json:"chat_join_request,omitempty"`
	MessageReaction          *MessageReactionUpdated   `json:"message_reaction,omitempty"`
}

// BotCommand is one entry of setMyCommands.
type BotCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
	// IsEphemeral marks a command that answers with an ephemeral message. The
	// stand keeps the flag; it does not make a message ephemeral.
	IsEphemeral bool `json:"is_ephemeral,omitempty"`
}

// BotCommandScope is the audience one list of commands is for. Type is
// "default", "all_private_chats", "all_group_chats", "all_chat_administrators",
// "chat", "chat_administrators" or "chat_member"; ChatID and UserID fill in
// the scopes that name a chat or a person. A scope with no Type is the default
// one.
type BotCommandScope struct {
	Type   string `json:"type"`
	ChatID int64  `json:"chat_id,omitempty"`
	UserID int64  `json:"user_id,omitempty"`
}
