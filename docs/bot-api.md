# The Bot API surface

This page describes the part of the tgfake server a bot talks to: the Bot API methods it serves, how it reads their parameters, what it answers, the refusals it shares with Telegram and what it does not implement. The code is in [`pkg/server`](../pkg/server): [`methods.go`](../pkg/server/methods.go), [`updates.go`](../pkg/server/updates.go), [`chat.go`](../pkg/server/chat.go), [`faults.go`](../pkg/server/faults.go), [`webapp.go`](../pkg/server/webapp.go), [`widgets.go`](../pkg/server/widgets.go) and [`response.go`](../pkg/server/response.go). The person's side of the same chats is the [simulation API](sim-api.md).

## Addressing

A bot calls `<origin>/bot<token>/<method>` where it would call `https://api.telegram.org/bot<token>/<method>`. Any HTTP method works. The method name is matched without regard to case (`getMe`, `getme` and `GETME` are the same method) and a trailing slash after it is ignored.

Any token is accepted unless the command was started with `--token` (or a Go test set `Options.Token`); then every other token is answered `401 Unauthorized`. A download from `/file/bot<token>/<file_path>` with another token is answered with the same `404 Not Found` as an unknown file, the way api.telegram.org's file endpoint does. Without a fixed token the stand remembers the token of the latest call, which is the token Mini App launch data is signed with ([mini-apps.md](mini-apps.md)).

The chat page at `/` and the routes under `/sim/` are served by the stand itself. Every other path that is not of the form `/bot<token>/<method>`, a request to a `/sim/` path with the wrong HTTP method included, is answered with the Bot API's own 404:

```json
{"ok":false,"error_code":404,"description":"Not Found"}
```

## Parameters

Parameters are read the way the Bot API reads them, so any library works unchanged ([`parseParams`](../pkg/server/methods.go)):

| Request | What is read |
|---------|--------------|
| `Content-Type: multipart/form-data` | The query string, form fields and file parts, including nested `attach://` references. |
| `Content-Type: application/json` | The query string and the top-level keys of a JSON object (up to 4 MiB). A string value is taken as is, `null` is an empty value, and any other value (a number, a boolean, an object, an array) is kept as its JSON text, so `"reply_markup": {...}` and `"reply_markup": "{...}"` mean the same. |
| anything else | The query string and an `application/x-www-form-urlencoded` body. |

A JSON body over the stand's limit is refused with `413 Request Entity Too Large: too many parameters`. Malformed query encoding, an unreadable body, a body that does not decode to a JSON object, or a malformed form or multipart body is refused with `400 Bad Request`. Media types are matched case-insensitively and allow parameters. Unlike TDLib, which can log a JSON parse error and continue with query parameters, the stand does not dispatch a partial request: a discarded body must not turn `setChatDescription` into a request to clear the description.

A parameter whose value is a Bot API object (`reply_markup`, `reply_parameters`, `allowed_updates`, `commands`, `scope`, `menu_button`, `rich_message`, `prices`) is JSON text, as on Telegram. A Boolean parameter (`ok`, `show_alert`, `protect_content`, `can_stop`, ...) is true when it reads `true`, `yes` or `1` in any case, as the Bot API server reads it, and false otherwise. A parameter the stand does not read is accepted, recorded in the outbox with the call, and has no other effect.

Send and edit methods require a non-zero integer `chat_id`. Chat information methods also resolve a configured `@channelusername`. Inline edits take `inline_message_id` instead of `chat_id` and `message_id`.

## Responses

Every answer is JSON in the Bot API envelope. A success is HTTP 200:

```json
{"ok":true,"result":{"can_join_groups":true,"can_read_all_group_messages":false,"first_name":"tgfake","id":7000000001,"is_bot":true,"supports_inline_queries":false,"username":"tgfake_bot"}}
```

An error carries its HTTP status as `error_code`, and `parameters.retry_after` when a [fault](sim-api.md#faults) sets one:

```json
{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 3","parameters":{"retry_after":3}}
```

A call is checked in this order: the token (401), query and body parsing, chat migration, a fault scheduled through the simulation API, then the method itself. Neither a query or body parse error nor a chat migration refusal consumes a scheduled fault. A fault can therefore answer any method, one the stand does not implement included, provided earlier checks pass. Every call that names a method, refused or not, is recorded in the outbox (`GET /sim/outbox`) with its parameters, status and response.

## Methods

| Method | Reads | Returns |
|--------|-------|---------|
| `getMe` | nothing | The bot's `User`: `id` 7000000001, `is_bot`, `first_name` (`--bot-name`), `username` (`--bot-username`), `can_join_groups` true, `can_read_all_group_messages` false, `supports_inline_queries` from `--inline` (false by default). |
| `getUpdates` | `offset`, `limit`, `timeout`, `allowed_updates` | An array of `Update`; see [getUpdates](#getupdates). |
| `setMyCommands` | `commands`, `scope`, `language_code` | `true`. One list per scope and per language; see [Commands](#commands). |
| `getMyCommands` | `scope`, `language_code` | The list registered for exactly that scope and language, `[]` when there is none. |
| `deleteMyCommands` | `scope`, `language_code` | `true`. Forgets that one list; a wider one shows through again. |
| `createForumTopic` | `chat_id`, `name`, optional `icon_color` and `icon_custom_emoji_id` | The created `ForumTopic`, including its `message_thread_id`. |
| `sendMessage` | `chat_id`, `text`, `parse_mode`, `reply_markup`, `reply_parameters` or `reply_to_message_id` and `allow_sending_without_reply`, `message_thread_id` | The sent `Message`. |
| `getFile` | `file_id` | A `File` with `file_path`, downloadable from `/file/bot<token>/<file_path>`. |
| `sendPhoto` | `chat_id`, `photo` (upload, known file id or URL), `caption`, `parse_mode`, `reply_markup`, reply parameters, `protect_content` | The sent `Message` with one `PhotoSize`. |
| `sendDocument` | Same, with `document` | The sent `Message` with a `Document`. |
| `sendVideo` | Same, with `video`; `width`, `height`, `duration` | The sent `Message` with a `Video`. |
| `sendAnimation` | Same, with `animation`; `width`, `height`, `duration` | The sent `Message` with an animation. |
| `sendAudio` | Same, with `audio`; `duration`, `performer`, `title` | The sent `Message` with an `Audio`. |
| `sendVoice` | Same, with `voice`; `duration` | The sent `Message` with a voice message. |
| `sendVideoNote` | `chat_id`, `video_note` (upload or known id), `duration`, `length`, keyboard, reply and protection parameters | The sent `Message` with a video note; no caption. |
| `sendWidget` | `chat_id`, `html`, `width`, `height`, `public_data`, `chat_data`, `caption`, `parse_mode`, `caption_entities`, `show_caption_above_media`, `allow_queries`, `is_shared`, keyboard, reply and protection parameters | The sent `Message` with an HTML `Widget`. |
| `sendSharedWidget` | `chat_id`, `widget_id`, `chat_data`, caption, keyboard, reply and protection parameters | Another `Message` showing the same shared widget and its current public data. |
| `editMessageWidgetData` | `chat_id` and `message_id`, or `inline_message_id`; optional `public_data`, `chat_data` | `true`; changes only the fields present, with an empty string clearing one. |
| `editSharedWidgetData` | `widget_id`, `public_data`, optional `cache_time` | `true`; changes public data in every message and forward of the shared widget. |
| `answerWidgetQuery` | `widget_query_id`, optional `data` | `true`; the result is available only to the widget that asked. |
| `sendMediaGroup` | `chat_id`, `media` (array of photo/video/audio/document input media), reply and protection parameters | An array of messages sharing a `media_group_id`. Photo/video may mix; audio and document albums must be homogeneous. |
| `sendLocation` | `chat_id`, `latitude`, `longitude`, keyboard, reply and protection parameters | A `Message` with a static location. |
| `sendVenue` | Same, plus `title`, `address`, Foursquare/Google place fields | A `Message` with a venue and its location. |
| `sendContact` | `chat_id`, `phone_number`, `first_name`, `last_name`, `vcard`, keyboard, reply and protection parameters | A `Message` with a contact. |
| `editMessageText` | `chat_id`, `message_id`, `text`, `parse_mode`, `reply_markup` | The edited `Message`, with `edit_date`. |
| `editMessageReplyMarkup` | `chat_id`, `message_id`, `reply_markup` | The edited `Message`. Without `reply_markup` the keyboard is removed. |
| `editMessageCaption` | Message target, `caption`, `parse_mode`, `reply_markup` | The edited `Message`, or `true` for an inline target. |
| `editMessageMedia` | Message target, `media` (photo/video/animation/audio/document), `reply_markup` | The edited `Message`, or `true` for an inline target. Album media keeps its type restrictions. |
| `copyMessage` | `chat_id`, `from_chat_id`, `message_id`, optional `caption`, keyboard, reply and protection parameters | A `MessageId`; the copy has no forward origin. A copied dice is thrown again. A replacement caption is applied only to copies of media kinds that can carry one. |
| `forwardMessage` | `chat_id`, `from_chat_id`, `message_id`, `protect_content` | A `Message` with `forward_origin`; protected source messages cannot be forwarded. |
| `copyMessages`, `forwardMessages` | Destination/source chat ids, `message_ids` array; `remove_caption` for copies, `protect_content` | An array of `MessageId`; missing, deleted and unforwardable service source messages are skipped and album grouping is preserved; when nothing survives the filter the call fails with `400 Bad Request: messages can't be forwarded`. Copied dice are thrown again, forwarded dice keep their values. |
| `deleteMessage` | `chat_id`, `message_id` | `true`; a forum topic's creation message cannot be deleted. |
| `deleteMessages` | `chat_id`, `message_ids` array | `true`; missing messages in a known chat are skipped, while one naming a forum topic's creation message refuses the whole call. |
| `sendChatAction` | `chat_id` (`action` is recorded, not read) | `true`. The chat shows "typing…" for 5 seconds. |
| `answerCallbackQuery` | `callback_query_id`, `text`, `show_alert` | `true`. The answer is kept in the chat's `callbacks`. |
| `sendInvoice` | `chat_id`, `title`, `description`, `payload`, `provider_token`, `currency`, `prices`, `start_parameter`, `reply_markup`, the reply and protection parameters | The sent `Message` with an `Invoice`; its `total_amount` is the sum of the prices. |
| `createInvoiceLink` | `title`, `description`, `payload`, `provider_token`, `currency`, `prices`, optional `subscription_period` | An invoice link for `POST /sim/invoice/pay`. |
| `answerPreCheckoutQuery` | `pre_checkout_query_id`, `ok`, `error_message` | `true`. Confirming one delivers the `successful_payment` service message. |
| `refundStarPayment` | `user_id`, `telegram_payment_charge_id` | `true`. Refunding a Stars charge delivers a `refunded_payment` service message. |
| `getStarTransactions` | `offset`, `limit` | The stand's paginated Stars invoice transactions, newest first. |
| `getMyStarBalance` | nothing | A `StarAmount` calculated from the stand's Stars invoice transactions. |
| `editUserStarSubscription` | `user_id`, `telegram_payment_charge_id`, `is_canceled` | `true`. Cancels or re-enables renewal by the initial charge ID. |
| `sendRichMessage` | `chat_id`, `rich_message` (`{"markdown": ...}` or `{"html": ...}`), `reply_markup`, the reply parameters | The sent `Message`; its `text` is the markdown, else the HTML. |
| `sendRichMessageDraft` | `chat_id`, `draft_id`, `rich_message`, `can_stop`, `keep_on_stop`, `message_thread_id` | `true`. |
| `setChatMenuButton` | `chat_id` (optional), `menu_button` | `true`; see [mini-apps.md](mini-apps.md#the-menu-button). |
| `getChatMenuButton` | `chat_id` (optional) | The `MenuButton` the chat shows. |
| `answerInlineQuery` | `inline_query_id`, `results` | `true`; keeps offered results for selection through `/sim/inline/choose`. |
| `answerWebAppQuery` | `web_app_query_id`, `result` | A `SentWebAppMessage`; sends a message on behalf of the user of an issued Mini App launch. |
| `savePreparedInlineMessage` | `user_id`, `result`, `allow_user_chats`, `allow_bot_chats`, `allow_group_chats`, `allow_channel_chats` | A `PreparedInlineMessage` for sharing through `/sim/webapp/share`. |
| `setWebhook` | `url`, `secret_token`, `allowed_updates`, `drop_pending_updates`, `max_connections`, `ip_address`, uploaded `certificate` | `true`; delivers queued updates by HTTP POST. An empty URL deletes the webhook. |
| `deleteWebhook` | `drop_pending_updates` | `true`; stops delivery and optionally clears the queue. |
| `getWebhookInfo` | nothing | URL, custom certificate flag, pending count, subscription, connection limit, configured IP and last delivery error. |
| `getChat` | `chat_id` | A `ChatFullInfo` for a known chat. |
| `getChatMember` | `chat_id`, `user_id` | A configured/inferred `ChatMember`; a known user outside the chat has status `left`. |
| `getChatAdministrators` | `chat_id` | Every creator/administrator member, other bots included, ordered by user id. |
| `getChatMemberCount` | `chat_id` | The number of present members. |
| `restrictChatMember` | `chat_id`, `user_id`, `permissions`, `use_independent_chat_permissions`, `until_date` | `true`; stores a restricted member, or a member when every permission is true. |
| `banChatMember` | `chat_id`, `user_id`, `until_date`, `revoke_messages` | `true`; stores the member as `kicked`. |
| `unbanChatMember` | `chat_id`, `user_id`, `only_if_banned` | `true`; stores the member as `left` when applicable. |
| `promoteChatMember` | `chat_id`, `user_id`, administrator `can_*` fields | `true`; stores an administrator, or demotes when every right is false. |
| `setChatPermissions` | `chat_id`, `permissions`, `use_independent_chat_permissions` | `true`; replaces the default permissions returned by `getChat`. |
| `setChatAdministratorCustomTitle` | `chat_id`, `user_id`, `custom_title` | `true`; changes the administrator member record. |
| `pinChatMessage` | `chat_id`, `message_id`, `disable_notification` | `true`; pins the message and posts the service message quoting it. |
| `unpinChatMessage` | `chat_id`, `message_id` optional | `true`; unpins the given message, or the most recent pin without one. |
| `unpinAllChatMessages` | `chat_id` | `true`; clears every pin. |
| `setChatTitle` | `chat_id`, `title` | `true`; renames a group, supergroup or channel, updates the configured chat information and emits a `new_chat_title` service message sent by the bot. |
| `setChatDescription` | `chat_id`, `description` | `true`; sets the description in the configured chat information. An empty or missing `description` clears the field. No service message, as in Telegram. |
| `approveChatJoinRequest`, `declineChatJoinRequest` | `chat_id`, `user_id` | `true`; consumes a pending simulated request. Approval adds the member. |
| `getUserProfilePhotos` | `user_id`, `offset`, `limit` | Configured profile photos; a known user has an empty list by default. |

Messages, updates, keyboards and the other objects have the shapes of the types in [`pkg/botapi`](../pkg/botapi/types.go).

## getUpdates

The stand creates `message` (text, incoming media, `web_app_data` or a payment service message), `callback_query`, `pre_checkout_query`, `inline_query`, `chosen_inline_result` and `stopped_message_generation` updates through the [simulation API](sim-api.md). Update ids start at 1 and grow by one for every update created; they are never reused, not even after `POST /sim/reset`, because a polling bot remembers the last id it confirmed and would drop anything numbered below it. Polling while a webhook is active returns HTTP 409; delete the webhook first.

| Parameter | Behaviour |
|-----------|-----------|
| `offset` | Confirms every pending update whose id is below it: those are forgotten, and the answer starts at `offset`. Missing or `0` confirms nothing. A negative offset counts from the end of the queue: `-1` keeps the newest update and forgets the rest, `-N` keeps the newest N. |
| `limit` | At most this many updates, 1 to 100. Missing, `0`, negative or above 100 means 100. |
| `timeout` | Seconds to hold the request open while nothing is pending. Missing or `0` answers at once. The wait is capped by `--poll-max` (`Options.MaxPollWait`), 30 s by default. A held request is answered as soon as an update is created, when the wait runs out, or when the server is closed; if the client goes away first, nothing is answered. |
| `allowed_updates` | A JSON array of kinds. A list replaces the subscription, an empty list `[]` means every kind, and a missing parameter or the literal `null` keeps whatever the previous poll asked for. A value that is not a JSON array is refused with `Bad Request: can't parse allowed_updates JSON array`. |

The subscription is remembered between polls, as Telegram remembers it for the token, and survives `POST /sim/reset`. It is applied when an update is created, not when it is delivered: an update of a kind the subscription excludes at that moment is never queued (its id is still used up), and an update already queued is delivered even if a later poll narrows the subscription. Updates stay pending until a later poll confirms them with its `offset`; a fault scheduled for `getUpdates` answers before the offset is applied, so a failed poll confirms nothing, unless it is an `after_apply` fault: that poll confirms its offset and only its answer is lost ([sim-api.md](sim-api.md#addressed-network-faults)).

A message the person sends gets a `bot_command` entity when its text starts with a command (`/start`, `/help@tgfake_bot`), and a `mention` entity when `mention` asked for the bot's `@username` in front of it. With `mention` the text starts with the mention, so it carries no `bot_command` entity. Entity offsets and lengths are counted in UTF-16 code units, as Telegram counts them.

## Chats and messages

A chat comes into being the first time either side writes to it. A positive id is a private chat and a negative id a group, unless the person's first message named another type. Message ids are numbered per chat from 1. A private chat the bot writes to before the person does carries no `first_name` or `username` until the person writes.

The bot's messages carry `from` as the bot's user. `parse_mode` is recorded and shown in the transcript, but the text is stored as sent: no formatting is parsed and no entities are produced for the bot's messages.

**Replies.** A send replies to a message named by `reply_parameters` (`{"message_id": N, "allow_sending_without_reply": true}`) or by the older `reply_to_message_id` with `allow_sending_without_reply=true`. The answer carries `reply_to_message`, the quoted message without its own quote. A reply to a message that is not in the chat, or was deleted, is refused unless `allow_sending_without_reply` is set, in which case the message goes out unthreaded.

**Forum topics.** `createForumTopic` requires a configured forum supergroup and a bot that is either the creator or an administrator with `can_manage_topics: true`. Names need not be unique. The creation service message opens the thread: its `message_id` is the returned `message_thread_id`. It carries `forum_topic_created` instead of message text and appears in the transcript and `message` updates. It cannot be copied or forwarded; bulk relays skip it. It cannot be edited or deleted either: `editMessageText` and `editMessageReplyMarkup` answer `Bad Request: message can't be edited`, `deleteMessage` answers `Bad Request: message can't be deleted`, and a `deleteMessages` batch naming it refuses the whole call, so nothing in that batch is removed. `icon_custom_emoji_id` is read as a number, the way the Bot API server reads one: the leading decimal digits are the number, so trailing text is ignored, while an omitted field, an explicit `0`, a leading `+` and a value that is not a number all give zero, which names no custom emoji, so the field is left out of the answer and of the creation message. Ids are not checked against the custom emoji sticker ids Telegram allows. `icon_color` follows the same reading: an omitted field, an explicitly empty one, an explicit `0` and a value with no leading digits, such as `garbage` or `+255`, all mean no color was chosen, and the stand then answers with its own deterministic default, blue `0x6FB9F0`. That default is the stand's choice, not a claim about which color of Telegram's palette a real server picks; a supplied non-zero color must be one of the six the Bot API documents.

The name is cleaned in two passes, as the Bot API server cleans a request string before TDLib reads it as a title. The request pass turns control characters, a tab included, into spaces, drops a carriage return and the invisible separators U+2028 to U+202E and the combining vertical lines, and keeps only the last mark of a run of directional marks. The title pass then turns the code points Telegram treats as blank into spaces, empties a name with no visible character left, and collapses runs of spaces, newlines and non-breaking spaces into one space before the result is trimmed. The `chat` of the creation message and of every message of the thread carries `is_forum: true` for a supergroup, the only chat type the Bot API serializes it for.

In a supergroup configured with `is_forum: true` (`POST /sim/chat/configure`), an explicit positive `message_thread_id` selects the topic for `sendMessage`. If the parameter is omitted, a reply via `reply_parameters.message_id` inherits the topic of the message it replies to. If neither supplies a topic, the message goes to General and carries neither topic field. A topic message carries both `message_thread_id` and `is_topic_message: true`. Both fields are preserved in `editMessageText` results, in `callback_query.message` when a button is pressed, and in the `GET /sim/chat/{id}` snapshot. Outside forum supergroups, `sendMessage` ignores the topic. For fixtures, `sendMessage` still accepts any positive thread ID without a prior creation. Other send methods do not read `message_thread_id` yet.

**Keyboards.** An inline keyboard is kept on the message. A reply keyboard, `remove_keyboard` and `force_reply` change the chat instead, as [Reply keyboards and requested replies](#reply-keyboards-and-requested-replies) describes, and a message that carries one of them cannot be edited (`Bad Request: message can't be edited`), as in Telegram. An empty `inline_keyboard` array or a value that is not a JSON object is accepted and dropped. Text, media, contact/location and rich messages keep keyboards under the same rules. A button must have exactly one action: `callback_data`, `url`, `web_app`, `switch_inline_query`, `switch_inline_query_current_chat`, `copy_text` or `pay`. Switch buttons open inline search on the chat page; copy buttons use the browser clipboard. `web_app` buttons are covered in [mini-apps.md](mini-apps.md). A `pay` button is the "Pay" button of an invoice: an invoice is sent with a keyboard that leads with one (`Bad Request: REPLY_MARKUP_BUY_EMPTY` when it has none or the markup is a reply keyboard, `remove_keyboard` or `force_reply`, `Bad Request: BUTTON_POS_INVALID` when it has one elsewhere), while any other message, and any edit of a keyboard, an invoice's included, refuses one with `Bad Request: BUTTON_TYPE_INVALID`.

**Edits.** The bot's own messages and messages sent via this bot can be edited, except one sent with a reply keyboard, `remove_keyboard` or `force_reply`, the service message of a chat rename, and the service message that opened a forum topic ([Forum topics](#forum-topics)). `editMessageText` replaces text and keyboard (omitted `reply_markup` removes it) and records `parse_mode`; `editMessageReplyMarkup` replaces the keyboard only. Caption/media edits use the same target and keyboard rules. A dice throw has no text, caption or media to edit: content edits of one are refused, while its inline keyboard follows the usual rules. An unchanged edit is refused. Keyboard equality includes every supported button action. Inline targets return `true`; ordinary targets return the edited message.

**Deletes.** `deleteMessage` marks a message, the bot's or the person's, as deleted. The text transcript leaves it out, the JSON transcript shows it with `"deleted": true`, and it can no longer be edited, replied to or tapped. Deleting the message that installed the chat's reply keyboard, or asked with `ForceReply`, also takes that control away.

**Files and media.** A file parameter accepts a multipart upload, an `attach://part_name` reference, a known file id of the same type or an HTTP(S) URL (except video notes). File ids are `file_1`, `file_2` and so on, with `file_unique_id` `ufile_1` and so on. A photo must decode as PNG, JPEG or GIF and is described by one `PhotoSize` with its real dimensions. Other media bytes are opaque: MIME type is detected, while dimensions, duration, performer and title come from supplied metadata; no codec probing or transcoding occurs. Incoming media uses the same file store; an incoming photo larger than 90 pixels on its long side also gets a 90-pixel JPEG thumbnail, listed first among its sizes, and its caption carries `caption_entities` for a mention and a leading command. `getFile` supplies the authenticated download path, while `/sim/file/{file_id}` serves the bytes to tests and the chat page. A stored upload is recorded as `<file name> (<size> bytes)` in the outbox.

**Inline and Mini App messages.** Enable `--inline` (`Options.InlineMode`) before injecting an inline query. Results support article, photo, video, audio, voice, document, gif, mpeg4_gif, static location, venue and contact; input message content supports text, static location, venue and contact. Media is resolved when selected, so cached ids must belong to this stand and remote URLs must be reachable. Selection adds a user message with `via_bot` and queues `chosen_inline_result`. A result with a keyboard also gets an `inline_message_id`, usable by all four edit methods. `answerWebAppQuery` consumes an issued launch query once. Prepared messages have a deterministic five-minute lifetime in the stand and enforce the designated user and allowed destination types.

**Webhooks.** Updates are delivered oldest first, one request at a time. A 2xx response confirms the update; failures retain it, update `last_error_date`/`last_error_message` and retry after one second. A JSON response containing `method` and parameters can call a Bot API method. Changing or deleting the webhook cancels an in-flight request without losing its queued update; `Close` cancels delivery and media URL downloads. Localhost/loopback HTTP URLs and arbitrary local ports are allowed so a test can run its receiver offline. Other URLs must be HTTPS on Telegram's allowed ports. For container test networks, `--allow-http-webhook` (`Options.AllowHTTPWebhook`) explicitly permits non-loopback HTTP URLs on any port, such as `http://bot:8080/webhook`. This exception is off by default; HTTPS URL and secret-token checks remain unchanged. Uploaded PEM certificates extend the client's trust roots. `max_connections` is reported but delivery stays serialized; `ip_address` is reported without overriding DNS.

**Chat information and moderation.** A chat starts with the bot as a member; injected users become members unless a test configured their status. `/sim/chat/configure` supplies metadata and membership, including administrators, restricted and absent users. Moderation methods mutate those same records, so `getChatMember`, `getChatAdministrators` and the member count immediately reflect them. Restriction and ban dates less than 30 seconds or more than 366 days ahead are stored as `0` (forever), matching Telegram. `/sim/user/profile` supplies photo sets using known photo ids. Configured information is copied and reset with the session.

Restricted members and default chat permissions include the complete current permission set, including `can_edit_tag`; required boolean fields are emitted even when false so strict Bot API clients such as python-telegram-bot 22.x can construct every `ChatMember` variant.

The bot must be an administrator with `can_restrict_members` for restrict, ban, unban and default permissions, `can_promote_members` for promotion and custom titles, or `can_change_info` for `setChatTitle` and `setChatDescription`; a creator needs no further rights. The stand refuses actions on itself, owners, and restriction/removal of administrators with Telegram's Bot API descriptions. Restriction, promotion, default permissions and custom titles are supergroup-only; title and description changes work in groups, supergroups and channels and are refused in private chats (`Bad Request: can't change private chat title` / `Bad Request: can't change private chat description`). A chat may be named by its configured public `@username` here, as in `getChat`. Expired temporary restrictions become `member` for a restricted member and `left` for a restricted non-member, as TDLib expires them; expired temporary bans become `left` when membership is next read or used.

For both metadata setters, a bot that left a group gets HTTP 403, `Forbidden: bot is not a member of the group chat`; a kicked bot gets `Forbidden: bot was kicked from the group chat`. For supergroups and channels, the corresponding suffix is `supergroup chat` or `channel chat`. A present bot without the required rights gets HTTP 400, `Bad Request: not enough rights to change chat title` or `Bad Request: not enough rights to set chat description`.

**Title and description normalization.** Each setter cleans only its own field. Input that is not valid UTF-8 fails with `Bad Request: strings must be encoded in UTF-8`, control characters other than the newline become spaces, carriage returns and U+2028-U+202E (including RTLO) are removed. Cleaning stops before a code point starting at cleaned byte offset 34,996 or later (zero-based). What survives maps TDLib's space characters to ordinary spaces, trims, truncates at a Unicode code point boundary (128 for titles, 255 for descriptions), then trims again. Invisible-only input becomes empty; joiners in visible text are preserved. Titles additionally collapse runs of spaces, newlines and non-breaking spaces to one space. An unchanged cleaned title returns `true` without creating a message. A cleaned-empty title fails with `Bad Request: title must be non-empty` after checking access but before checking chat type or administrator rights.

Descriptions preserve internal spacing. Whitespace-only input clears an existing description. When the cleaned value equals the current one, including whitespace-only or explicit empty input for an already empty field, the setter returns `Bad Request: chat description is not modified`.

A rename arrives as `message` in groups and supergroups, or `channel_post` in channels. `allowed_updates` filters it by that kind. `copyMessage` and `forwardMessage` refuse the rename service message; `copyMessages` and `forwardMessages` skip it and relay eligible messages in order.

**Pinned messages.** A chat keeps multiple pinned messages and selects the most recently sent message, regardless of pin order. `pinChatMessage` adds one and posts the service message the person would see: the bot is its sender outside channels (a channel post has the channel as `sender_chat` and no `from`), its `pinned_message` quotes the pinned message, and it lands in the transcript and in the next poll as `message`, or `channel_post` in a channel. `getChat` answers the most recent pin as `pinned_message` of the `ChatFullInfo`; a configured `pinned_message` remains visible until a live pin, an unpin of that message, a delete of that message, or an unpin-all takes over; once one does, reconfiguring the same fixture does not restore it. Unpinning an unrelated message leaves it intact. `unpinChatMessage` without `message_id` unpins the most recent pin, and `unpinAllChatMessages` clears them all; deleting a pinned message takes it off the pin list. In a private chat no rights are needed. Elsewhere the bot must be the creator or an administrator - an administrator needs `can_pin_messages` in a group or supergroup and `can_edit_messages` in a channel, the rights the Bot API documentation names. For pin and unpin, chat write access is checked before target lookup, and a missing target is reported before insufficient pin rights. Re-pinning a pinned message (including a configured pin without a transcript message) and unpinning an otherwise pinnable non-service message that is not pinned are no-op successes. Unpinning a service message is refused with `Bad Request: service messages can't be pinned`. A pin service message cannot be edited, copied or forwarded; bulk copy and forward skip it.

**Callback queries.** A tap through the simulation API mints a query id `cbq-1`, `cbq-2` and so on. A query takes one answer: once answered it is forgotten, so a second answer is refused like an unknown one, and so is an answer to a query minted before a reset. The answers are listed in the chat's `callbacks` with their `text` and `show_alert`.

**Rich messages and drafts (Bot API 10.1).** `sendRichMessage` stores a message whose text is the `markdown` of `rich_message`, else its `html`, and which the transcript marks as rich. `sendRichMessageDraft` keeps the latest revision of each `draft_id` in the chat (its `markdown` only) and counts the revisions. A draft is not a message: it expires 30 seconds after its last revision (`draftLifetime`), each revision renewing the lifetime, and an expired draft leaves no trace in the transcript. The calls stay in the outbox.

**Stopping a draft (Bot API 10.3).** A revision with `can_stop=true` shows the person a Stop button under the draft; each revision replaces the previous one's `can_stop` and `keep_on_stop`. Pressing it (`POST /sim/draft/stop`) queues a `stopped_message_generation` update carrying the chat, the revision's `message_thread_id` when it had one, and the `draft_id`. The draft leaves the transcript at once unless its latest revision set `keep_on_stop=true`, in which case it stays without the Stop button until it expires; a new revision with `can_stop=true` shows the button again. A later revision of a stopped draft is accepted: the Bot API documentation does not say what Telegram answers to one.

**HTML widgets.** `sendWidget` stores the immutable HTML and size anchors in `message.widget`, together with opaque `public_data` and per-message `chat_data`. HTML is 1-32768 bytes of valid UTF-8 without NUL and at most 4096 bytes after zlib compression at level 9. Either state is 0-1024 bytes and the caption is at most 1024 characters. `allow_queries` permits data requests; `is_shared` also returns a `widget.id` such as `widget-1`. `sendSharedWidget` uses that id, keeps the code and current public state, and gives the new message its own chat state. Shared ids and widget query ids keep growing across a reset.

`editMessageWidgetData` changes only the state fields present in the call and never sets `edit_date` or the transcript's `edited` flag. On a shared widget its public edit reaches every original and forward. `editSharedWidgetData` does the same by id and retains the refresh period, 30 seconds initially; `cache_time` below 5 is refused and above 3600 is clamped. An edit that changes nothing is `Bad Request: message is not modified`.

A widget cannot be copied. Forwarding clears `chat_data`; a static forward keeps a snapshot of `public_data` and cannot make requests, while a shared forward follows the shared public state and may make requests when they were allowed. Such a request arrives as `shared_widget_query` with no chat or message location. An original arrives as `widget_query` with `type: {"type":"data"}`, 1-64 bytes of `data`, the authenticated user and the message coordinates. Both update kinds participate in `allowed_updates` and webhooks. `answerWidgetQuery` takes one answer of at most 1024 bytes; it changes no state. A second answer, or one after reset, uses the usual invalid-query refusal.

On the chat page every widget runs in a sandboxed iframe. CSP blocks subresource loads and connections, and the supplied `TelegramWidget` supports `chatData`, `publicData`, `viewer`, `chatType`, `isForward`, `isPreview`, theme properties and events, `onEvent`/`offEvent`, `request`, `ready`, `openLink`, `openTelegramLink`, `copyText`, `watchPublicData`/`unwatchPublicData`, `setResizeAnchor`, content safe-area values and no-op haptics. State edits are pushed into the existing iframe, `chatDataChanged` before `publicDataChanged`, so the page is not restarted. A request's Promise receives the answer or `NOT_ALLOWED`, `BUSY`, `FAILED` or `TIMEOUT` after 15 seconds. The Bot API accepts an answer only within those 15 seconds.

This is a browser JavaScript approximation for debugging, not Telegram's QuickJS engine, widget-profile validator or a security boundary. Browser-only APIs may work, Web Storage is unavailable, and shared state is pushed immediately rather than polled at `cache_time`. A static page cannot reliably stop a widget navigating its own iframe, so self-navigation can still make a network request despite CSP. Do not put secrets in widget code or state.

**Typing.** `sendChatAction` makes the chat show "typing…" for 5 seconds (`typingWindow`), whatever the `action`.

## Commands

`setMyCommands` keeps one list per `scope` and per `language_code`, as Telegram keeps them, each command trimmed and without a leading `/`; no `commands` at all, or `null`, is an empty list. `getMyCommands` answers the list registered for exactly the scope and the language it names, `[]` when there is none ("If commands aren't set, an empty list is returned"), and `deleteMyCommands` forgets exactly that list so a wider one shows through again.

What a user sees in the menu is another list: the one the chain the Bot API documents under "Determining list of commands" reaches first, walked from the user's scope downwards. The stand resolves it in [`Server.CommandsFor`](go.md#reading-what-the-bot-did). From `chat` in a private chat the chain is `chat` with the language, `chat`, `all_private_chats` with the language, `all_private_chats`, `default` with the language, `default`. From `chat_member` in a group it is `chat_member`, `chat_administrators` (administrators only), `chat`, `all_chat_administrators` (administrators only), `all_group_chats`, `default`, each tried with the language before without one. A list registered for another language answers nothing and leaves the next step of the chain to answer.

A scope names its chat by integer id, given as a number or a string of digits, or by the `@username` of a configured group or channel, the way the chat information methods resolve one; a username the stand cannot resolve is answered the way Telegram answers it, `Bad Request: chat not found`. A chat with a positive id the stand has not seen is a private chat, a negative one a group, so the administrator and member scopes are refused for the first. `is_ephemeral` of a command is kept and answered back, but a message is never ephemeral.

## Payments

`sendInvoice` stores an invoice message. Its `total_amount` is the sum of the `prices`, the title is cut to 64 characters and the description to 255, as Telegram cuts them, and the `payload` is kept for the pre-checkout query and the payment service message: it is not part of the wire `Invoice` object, as on Telegram. An invoice can be forwarded but not copied, and its text cannot be edited. An invoice sent without a keyboard (or with an empty one) carries Telegram's own Pay button in `reply_markup`, as api.telegram.org returns it: `{"inline_keyboard":[[{"text":"Pay ⭐️150","pay":true}]]}`. Telegram writes that label in a language of its choosing (seen live as `Заплатить ⭐️1`); the stand writes English, `Pay ⭐️<total>` for Stars and otherwise `Pay <total> <currency>` with the total scaled by the currency's exponent from Telegram's [currencies.json](https://core.telegram.org/bots/payments/currencies.json), `Pay 1.50 USD`. Find the button by `pay`, not by its text.

The person pays an invoice with `POST /sim/invoice/pay`, which queues a `pre_checkout_query`. The query carries the currency, the total and the payload of the invoice itself, so a bot that re-checks the price against its own catalogue meets whatever the invoice said - including a price that has moved on since. The query takes exactly one answer: `answerPreCheckoutQuery` refuses the second one the way it refuses a query it never issued. Confirming one with `ok=true` appends a `successful_payment` service message to the chat and queues it, as Telegram does once the money is taken; refusing one takes no money and delivers nothing. `POST /sim/payment` delivers a payment service message of its own, for a charge taken elsewhere and for a `refunded_payment`. On the chat page an invoice shows its Pay button, Telegram's own when its keyboard has none, and a tap on it is `POST /sim/invoice/pay`.

A bot can pass the payer's `user_id` and the charge ID from the original `successful_payment` to `refundStarPayment`. The stand queues a refund for the original amount, currency and payload. An unknown charge, a non-Stars charge or a charge belonging to another payer returns `CHARGE_ID_INVALID`. A second refund returns `CHARGE_ALREADY_REFUNDED`. Injected Stars refunds also mark the charge as refunded.

`createInvoiceLink` validates the same invoice fields as `sendInvoice` and returns a simulated `https://t.me/$tgfake-…` link. Pass it as `invoice_link` to `POST /sim/invoice/pay` to create the pre-checkout without a chat invoice message. Use the link through the simulation API; business connections and the Mini App frame's invoice sheet are outside this flow.

`getStarTransactions` lists the stand's Stars invoice charges and their refunds in reverse recording order, independently of update delivery. Each charge ID appears once with a `source` and once with a `receiver` if refunded. Both use the original payer, amount and invoice payload. If a refund is injected before its charge, the pair enters the history when the charge arrives. `getMyStarBalance` counts these credits and refunds from zero. Reset clears both views. Gifts, withdrawals and other non-invoice Stars transactions are outside this model.

A linked Stars invoice can set `subscription_period=2592000` with a price of up to 10000 Stars. The first successful payment carries `is_recurring`, `is_first_recurring`, and its expiration time. `editUserStarSubscription` uses the initial charge ID and payer; setting `is_canceled` keeps the current paid period intact. The simulation can [renew the charge](sim-api.md#post-siminvoicerenew) once that period ends.

`start_parameter` is kept on the invoice and answered back on the wire, empty when the bot gave none. A currency other than `XTR` needs a `provider_token`, which the stand takes whatever it is; `max_tip_amount`, `suggested_tip_amounts`, `provider_data`, the photo and `need_*` fields are recorded and have no other effect. Order info and shipping are not modelled: neither `PreCheckoutQuery` nor `SuccessfulPayment` carries an `order_info`.

## Limits

| Limit | Value |
|-------|-------|
| `text` of `sendMessage` and `editMessageText` | 1 to 4096 characters, counted as Unicode code points. |
| `caption` of `sendPhoto` and `sendDocument` | At most 1024 characters. |
| `callback_data` of a button | At most 64 bytes. |
| `photo` upload | 10 MiB. |
| other media upload | 50 MiB. |
| URL download | 5 MiB for photos, 20 MiB for other media. |
| `getFile` download | 20 MiB. |
| a photo the person sends | width and height adding up to at most 10000 pixels. |
| media album | At most 10 items; the Bot API server also accepts a singleton. |
| `message_ids` array | 1 to 100 ids. |
| inline results | At most 50; result ids contain 1 to 64 bytes. |
| prepared message | 5 minutes in the stand. |
| `copy_text.text` | 1 to 256 characters. |
| widget `html` | 1 to 32768 UTF-8 bytes without NUL, and at most 4096 bytes after zlib level 9 compression. |
| widget `public_data`, `chat_data`, or a widget query answer | At most 1024 bytes each. |
| widget request `data` | 1 to 64 bytes. |
| shared widget `cache_time` | 5 to 3600 seconds; larger values are clamped, 30 by default. |
| a bot command | 1 to 32 lower-case Latin letters, digits and `_` after trimming and dropping a leading `/`; its description 1 to 256 characters after trimming. |
| `title` of `sendInvoice` | Not blank; cut to 64 characters. |
| `description` of `sendInvoice` | Not empty; cut to 255 characters. |
| `payload` of `sendInvoice` | 1 to 128 bytes. |
| `prices` of `sendInvoice` | At least one item, exactly one for payments in Telegram Stars; an item may be negative (a discount), the total has to be positive. |
| `limit` of `getUpdates` | 100. |
| a draft's lifetime | 30 seconds after its last revision. |
| "typing…" after `sendChatAction` | 5 seconds. |

## Strict where Telegram is strict

The stand refuses what api.telegram.org refuses, with the HTTP status as `error_code` and the description in Telegram's wording, so the mistake shows up in the test and not in a user's chat. Every refusal is a 400 unless stated otherwise. For keyboards, a button with more than one action, which Telegram reads as its first, is refused so an ambiguous keyboard never passes.

| Call | Refused when | Description |
|------|--------------|-------------|
| any method | the token is not the one of `--token` (401) | `Unauthorized` |
| a `/file/bot<token>/` download | the token is not the one of `--token` (404) | `Not Found` |
| any method the stand does not serve | always (404) | `Not Found: method not found` |
| a path that is not `/bot<token>/<method>` | always (404) | `Not Found` |
| `createForumTopic` | `chat_id` is empty / chat is unknown | `Bad Request: chat_id is empty` / `Bad Request: chat not found` |
| same | chat is not a configured forum supergroup | `Bad Request: the chat is not a forum` |
| same | bot lacks topic management rights | `Bad Request: not enough rights to create a topic` |
| same | the name has no visible character after cleaning (spaces, control characters, newlines and invisible marks only) / the cleaned name exceeds 128 Unicode characters | `Bad Request: name must be non-empty` / `Bad Request: topic name is too long` (the stand rejects rather than truncating to enforce the documented limit) |
| same | supplied color is not one of the [six documented colors](https://core.telegram.org/bots/api#createforumtopic) | `Bad Request: invalid icon color specified` |
| `getUpdates` | `allowed_updates` is not a JSON array | `Bad Request: can't parse allowed_updates JSON array` |
| `setMyCommands` | `commands` is not JSON / not an array | `Bad Request: can't parse commands JSON object` / `Bad Request: expected an Array of BotCommand` |
| same | a command is not an object, or has no `command` or `description` | `Bad Request: can't parse BotCommand: expected an Object` / `...: Can't find field "command"` / `...: Can't find field "description"` |
| same | after trimming and dropping a leading `/`, a command is empty or past 32 characters | `Bad Request: command must be non-empty` / `Bad Request: command length must not exceed 32` |
| same | a command holds anything but lower-case Latin letters, digits and `_` | `Bad Request: BOT_COMMAND_INVALID` |
| same | after trimming, a description is empty or past 256 characters | `Bad Request: command description must be non-empty` / `Bad Request: command description length must not exceed 256` |
| `setMyCommands`, `getMyCommands`, `deleteMyCommands` | `scope` is not JSON / not a JSON object | `Bad Request: can't parse BotCommandScope JSON object` / `Bad Request: can't parse BotCommandScope: BotCommandScope must be an Object` |
| same | `scope.type` is missing / not a string / not one of the seven the Bot API defines | `Bad Request: can't parse BotCommandScope: Can't find field "type"` / `...: Field "type" must be of type String` / `...: Unsupported type specified` |
| same | a chat scope has no `chat_id` / an empty one | `Bad Request: can't parse BotCommandScope: Can't find field "chat_id"` / `...: Empty chat_id specified` |
| same | a `chat_member` scope has no `user_id` / one that is not an integer / one that is not positive | `Bad Request: can't parse BotCommandScope: Can't find field "user_id"` / `...: Field "user_id" must be a valid Number` / `...: Invalid user_id specified` |
| same | a chat scope names a username that is not a configured group or channel, or chat 0 | `Bad Request: chat not found` |
| same | a `chat_administrators` or `chat_member` scope names a private chat / a scope names a channel | `Bad Request: can't use specified scope in private chats` / `Bad Request: can't change commands in channel chats` |
| same | `language_code` is neither empty nor two lower-case Latin letters | `Bad Request: invalid language code specified` |
| `sendMessage`, `sendPhoto`, `sendDocument`, `editMessageText`, `editMessageReplyMarkup`, `deleteMessage`, `sendChatAction`, `sendRichMessage`, `sendRichMessageDraft` | `chat_id` is missing, zero or not an integer | `Bad Request: chat_id is empty` |
| `sendMessage`, `editMessageText` | `text` is empty | `Bad Request: message text is empty` |
| `sendMessage`, `editMessageText` | `text` is over 4096 characters | `Bad Request: message is too long` |
| `sendMessage`, `sendPhoto`, `sendDocument`, `sendRichMessage`, `editMessageText`, `editMessageReplyMarkup` | `inline_keyboard` is not an array, `null` included: what a library sends for a keyboard built from no rows | `Bad Request: field "inline_keyboard" must be of type Array` |
| same | a button has no action, only `text` | `Bad Request: can't parse InlineKeyboardButton: Text buttons are not allowed in the inline keyboard` |
| same | a button has more than one of `callback_data`, `url` and `web_app` (stricter than Telegram, see above) | `Bad Request: BUTTON_TYPE_INVALID` |
| same | `callback_data` is over 64 bytes | `Bad Request: BUTTON_DATA_INVALID` |
| same | a `web_app` button in a chat that is not private | `Bad Request: BUTTON_TYPE_INVALID` |
| same | a `web_app` button whose address is not absolute http(s) | `Bad Request: inline keyboard button Web App URL '<url>' is invalid` |
| same | a `web_app` button to plain http on a host other than this machine | `Bad Request: inline keyboard button Web App URL '<url>' is invalid: Only HTTPS links are allowed` |
| `sendMessage`, `sendPhoto`, `sendDocument`, `sendRichMessage` | `reply_parameters` is not a JSON object | `Bad Request: can't parse reply parameters JSON object` |
| same | the message replied to is not in the chat or was deleted, and `allow_sending_without_reply` is not set | `Bad Request: message to be replied not found` |
| media send | no upload or file reference | `Bad Request: there is no photo in the request` (the corresponding media name for other methods) |
| `sendPhoto`, `sendDocument` | the upload is over 10 MiB (photo) or 50 MiB (document) | `Bad Request: file is too big` |
| `sendPhoto`, `sendDocument` | `caption` is over 1024 characters | `Bad Request: message caption is too long` |
| `sendPhoto` | the upload is not a PNG, JPEG or GIF image | `Bad Request: IMAGE_PROCESS_FAILED` |
| `editMessageText`, `editMessageReplyMarkup` | the message is not in the chat or was deleted | `Bad Request: message to edit not found` |
| same | the message is the person's, not the bot's | `Bad Request: message can't be edited` |
| same | neither the text nor the keyboard would change | `Bad Request: message is not modified: specified new message content and reply markup are exactly the same as a current content and reply markup of the message` |
| `deleteMessage` | the message is not in the chat or was already deleted | `Bad Request: message to delete not found` |
| `pinChatMessage`, `unpinChatMessage`, `unpinAllChatMessages` | `chat_id` is missing or empty | `Bad Request: chat_id is empty` |
| same | the public `@username` is unknown, or the numeric prefix is zero, absent (e.g. `abc`), or names an unknown chat | `Bad Request: chat not found` |
| same | bot is kicked or not a member (`<type>` is `group`, `supergroup` or `channel`) | 403 `Forbidden: bot was kicked from the <type> chat` / `Forbidden: bot is not a member of the <type> chat` |
| same | a member lacks `can_pin_messages` in a group or supergroup, or without `can_edit_messages` in a channel | `Bad Request: not enough rights to manage pinned messages in the chat` |
| `pinChatMessage`, `unpinChatMessage` | the target is a service message | `Bad Request: service messages can't be pinned` |
| `pinChatMessage` | the message is not in the chat or was deleted | `Bad Request: message to pin not found` |
| `unpinChatMessage` | `message_id` names no message of the chat or a deleted one | `Bad Request: message to unpin not found` |
| same | no `message_id` (or an ID parsed as zero) and nothing is pinned | `Bad Request: message to unpin not found` |
| `deleteMessage`, `deleteMessages` | the message is the service message that opened a forum topic | `Bad Request: message can't be deleted` |
| `answerCallbackQuery` | `callback_query_id` is empty, the stand never issued the query, it was minted before a reset, or it was already answered | `Bad Request: query is too old and response timeout expired or query ID is invalid` |
| `sendInvoice` | `chat_id` is missing, zero or not an integer | `Bad Request: chat_id is empty` |
| same | `title`, `description`, `payload`, `currency` or `prices` is empty, checked in that order | `Bad Request: parameter "<name>" is required` |
| same | `payload` is not UTF-8 | `Bad Request: the payload must be encoded in UTF-8` |
| same | `prices` is not JSON / not an array | `Bad Request: can't parse prices JSON object` / `Bad Request: expected an Array of LabeledPrice` |
| same | a price is not an object, has no or an empty `label`, or no `amount` | `Bad Request: can't parse LabeledPrice: LabeledPrice must be an Object` / `...: Can't find field "label"` / `...: LabeledPrice label must be non-empty` / `...: Can't find field "amount"` |
| same | an `amount` is not an integer (a number or a string of digits) | `Bad Request: can't parse LabeledPrice: Field "amount" must be a valid Number` |
| same | `prices` is an empty array | `Bad Request: there must be at least one price part` |
| same | an `amount` is past 999999999999 either way | `Bad Request: too big amount of the currency specified` |
| same | the total of the prices is zero or negative / past 999999999999 | `Bad Request: total price must be positive` / `Bad Request: total price is too big` |
| same | `title` is nothing but spaces | `Bad Request: INVOICE_TITLE_INVALID` |
| same | `payload` is past 128 bytes | `Bad Request: INVOICE_PAYLOAD_INVALID` |
| same | `currency` is not `XTR` and `provider_token` is empty | `Bad Request: PAYMENT_PROVIDER_INVALID` |
| same | `currency` is `XTR` and `prices` does not hold exactly one item | `Bad Request: STARS_INVOICE_INVALID` |
| same | a keyboard has no Pay button, or the markup is a reply keyboard, `remove_keyboard` or `force_reply` (a reply keyboard beside a Pay button included) / has one, but not first in the first row | `Bad Request: REPLY_MARKUP_BUY_EMPTY` / `Bad Request: BUTTON_POS_INVALID` |
| `editMessageText` | the message is an invoice | `Bad Request: message can't be edited` |
| `copyMessage` | the message is an invoice | `Bad Request: the message can't be copied` |
| `answerPreCheckoutQuery` | `ok` is not true and `error_message` is empty | `Bad Request: parameter "error_message" is required` |
| same | `pre_checkout_query_id` is empty, the stand never issued the query, it was minted before a reset, or it was already answered | `Bad Request: query is too old and response timeout expired or query ID is invalid` |
| `sendRichMessage` | `rich_message` is not a JSON object with a non-empty `markdown` or `html` | `Bad Request: can't parse rich_message JSON object` |
| `sendRichMessageDraft` | `draft_id` is missing, zero or not an integer | `Bad Request: draft_id must be a non-zero integer` |
| same | `rich_message` is missing or not a JSON object | `Bad Request: can't parse rich_message JSON object` |
| `setChatMenuButton` | `menu_button` is not a JSON object | `Bad Request: can't parse menu button JSON object` |
| same | `type` is not `commands`, `web_app` or `default` | `Bad Request: unsupported menu button type` |
| same | a `web_app` button with empty `text` | `Bad Request: menu button text is empty` |
| same | a `web_app` button with no `web_app` object | `Bad Request: menu button Web App URL '' is invalid` |
| same | a `web_app` address Telegram would not open | `Bad Request: menu button Web App URL '<url>' is invalid`, with `: Only HTTPS links are allowed` for plain http to another host |
| `setChatMenuButton`, `getChatMenuButton` | `chat_id` is given and is not a positive integer (a group's id included) | `Bad Request: Invalid chat_id specified` |

`setChatMenuButton` checks the button before the chat, as the Bot API does. A refused call stores no message, replaces no keyboard and uses up no callback query.

Additional refusals for the extended methods:

| Call | Refused when | Description |
|------|--------------|-------------|
| `getFile` | no id / unknown id / file over 20 MiB | `Bad Request: file_id not specified` / `Bad Request: wrong file_id or the file is temporarily unavailable` / `Bad Request: file is too big` |
| media send | unknown or wrong-type file id / oversized caption or bytes | The same file-id, caption and size errors as above. |
| `sendMediaGroup` | empty / over 10 items / mixed audio or document album | `Bad Request: there are no messages to send` / `Bad Request: too many messages to send as an album` / `Bad Request: audio can't be mixed with other media types` (or `document`) |
| media edit | target missing, deleted, not editable or unchanged | The same edit errors as above. |
| `copyMessage`, `forwardMessage` | missing/deleted source | `Bad Request: message to copy not found` / `Bad Request: message to forward not found` |
| `forwardMessage` | protected source | `Bad Request: message can't be forwarded` |
| bulk copy/forward/delete | missing, malformed, empty, oversized or invalid ids | `Bad Request: message identifiers are not specified`, `can't parse message_ids JSON object`, `expected an Array of message identifiers`, `too many message identifiers specified` or `invalid message identifier specified`, each with `Bad Request: `. |
| location send | missing coordinates / invalid coordinates | `Bad Request: latitude is empty` / `Bad Request: longitude is empty` / `Bad Request: invalid location specified` |
| contact send | missing phone or first name | `Bad Request: phone_number is empty` / `Bad Request: first_name is empty` |
| inline answer | unknown/already answered query / over 50 results / invalid or duplicate result id | The query error above / `Bad Request: too many inline query results specified` / `Bad Request: RESULT_ID_INVALID` / `Bad Request: RESULT_ID_DUPLICATE`. |
| `answerWebAppQuery` | launch query unknown, reset or already consumed | The query error above. |
| chat information | chat unknown / invalid or unknown user | `Bad Request: chat not found` / `Bad Request: invalid user_id specified` / `Bad Request: user not found` |
| any method naming an upgraded basic group | always | `Bad Request: group chat was upgraded to a supergroup chat`, with `parameters.migrate_to_chat_id` |
| `getUpdates` | webhook active (409) | `Conflict: can't use getUpdates method while webhook is active; use deleteWebhook to delete the webhook first` |
| `setWebhook` | malformed URL / external HTTP / unsupported external port | `Bad Request: invalid webhook URL specified` / `Bad Request: bad webhook: An HTTPS URL must be provided for webhook` / `Bad Request: bad webhook: Webhook can be set up only on ports 80, 88, 443 or 8443` |
| `setWebhook` | secret over 256 bytes / characters outside A-Z, a-z, 0-9, `_`, `-` | `Bad Request: secret token is too long` / `Bad Request: secret token contains illegal characters` |
| `sendWidget` | HTML empty, invalid UTF-8 or containing NUL / raw or compressed HTML too large | `Bad Request: INPUT_MEDIA_WIDGET_HTML_INVALID` / `Bad Request: INPUT_MEDIA_WIDGET_TOO_LARGE` |
| widget send or edit | `public_data` or `chat_data` over 1024 bytes | `Bad Request: INPUT_MEDIA_WIDGET_DATA_INVALID` |
| `sendWidget`, `sendSharedWidget` | caption over 1024 characters | `Bad Request: message caption is too long` |
| `sendSharedWidget`, `editSharedWidgetData` | unknown/reset `widget_id` | `Bad Request: widget not found` |
| `editSharedWidgetData` | `public_data` omitted / `cache_time` below 5 | `Bad Request: parameter "public_data" is required` / `Bad Request: CACHE_TIME_INVALID` |
| widget data edit | target missing, deleted, not a widget or a forward / unchanged | `Bad Request: message can't be edited` (the usual target error when missing) / `Bad Request: message is not modified` |
| `answerWidgetQuery` | answer over 1024 bytes / unknown, reset or already answered query | `Bad Request: data is too long` / the usual invalid-query error above |
| `copyMessage`, `copyMessages` | source is a widget | `Bad Request: the message can't be copied` |
| `copyMessages`, `forwardMessages` | all source IDs are missing or deleted | `Bad Request: there are no messages to forward` |
| same | after missing IDs are skipped, only pin service messages remain | `Bad Request: messages can't be forwarded` |
| `copyMessage`, `forwardMessage` | source is a pin service message | `Bad Request: the message can't be copied` / `Bad Request: the message can't be forwarded` |

The stand checks copied text length with `BUTTON_COPY_TEXT_INVALID`. Certificate decoding failures currently use `Bad Request: invalid certificate` rather than OpenSSL's platform-specific diagnostic; this is a deliberate validation approximation. Delivery/network diagnostics come from Go's HTTP client. Advanced parameters not listed here are recorded without affecting state.

## Not implemented

- Methods outside the [table above](#methods) answer `404` with `Not Found: method not found`, including stickers, polls, `sendDice`, live photos, games and forum topic methods other than `createForumTopic`. A person's dice throw reaches the bot through [`dice` on `POST /sim/message`](sim-api.md#dice). Private-chat topics are not supported.
- Incoming location/contact messages, `edited_message`, membership and reaction updates are not injected. Channel posts cannot be injected directly; a channel rename generates one. Chat configuration changes no update queue.
- Inline games/stickers, rich input content, cache behavior, pagination buttons and query timeouts are not modelled. `cache_time`, `is_personal`, `next_offset` and the inline results button are only recorded. Inline widget message content and widget previews are not implemented.
- Widget wallet cards, `sign_data` and `sent_transaction` queries are not modelled; only `type: {"type":"data"}` is produced. The chat page uses browser JavaScript rather than QuickJS and does not enforce Telegram's full widget DOM/CSS profile or Web Storage.
- Payments go no further than a bot can see: a payment provider, shipping, order info and `order_info` on the pre-checkout query and the payment are not modelled, `shipping_query` is never sent, and a charge can only be taken or returned - never left pending. `is_ephemeral` of a command is kept but a message is never ephemeral.
- Media thumbnails, codec validation, live locations, full Telegram membership/permission enforcement and service-message copy restrictions other than invoices, pin service messages, chat rename service messages or forum topic creation messages are not modelled. Inline media edits currently resolve uploads as ordinary edits; Telegram permits only existing ids and URLs for inline targets.
- Formatting: `parse_mode` is not parsed, so `can't parse entities` never happens on its own. Schedule a fault with `contains` to see it ([sim-api.md](sim-api.md#faults)).
- Reply keyboards support ordinary text buttons. Contact/location/poll requests and other special button actions are not simulated. `selective` is retained but not scoped to individual group members; the menu and ForceReply request are chat-wide.
- Rate limits are not enforced. A `429` happens only when a fault is scheduled.
- Two concurrent polls are answered from the same queue; only the polling/webhook conflict is implemented.

## Reply keyboards and requested replies

Successful sends keep `ReplyKeyboardMarkup` as chat state, with `keyboard`,
`resize_keyboard`, `one_time_keyboard`, `is_persistent` and
`input_field_placeholder`. An ordinary message or an inline keyboard leaves
that menu installed. `ReplyKeyboardRemove` removes it immediately; an old
button then fails simulation with 404 and no update. Inline callbacks retain
their separate meaning.

`reply_markup` is read the way the Bot API server reads it. A reply button is
an object with `text` or the text alone as a string (`{"keyboard":[["Yes","No"]]}`).
A markup is one kind only, in this order: a `keyboard` with at least one row,
else an `inline_keyboard`, else `remove_keyboard` (or its old name
`hide_keyboard`), else `force_reply`. So `{"keyboard":[["A"]],"remove_keyboard":true}`
installs the keyboard, and an inline keyboard with `"force_reply":true` asks
for no reply. A button without text is dropped, and so is a row left empty; a
keyboard of such buttons alone is no markup at all, as TDLib reads it. A
keyboard the Bot API server cannot read is refused in its words:

| `keyboard` | Refusal |
|------------|---------|
| not an array, `null` included | `Bad Request: field "keyboard" must be of type Array` |
| a row that is neither an array nor `null` | `Bad Request: expected an Array of KeyboardButton` |
| a button that is neither a string nor an object | `Bad Request: can't parse KeyboardButton: KeyboardButton must be a String or an Object` |
| a button object without `text` | `Bad Request: can't parse KeyboardButton: Can't find field "text"` |
| a `text` that is neither a string nor a number | `Bad Request: can't parse KeyboardButton: Field "text" must be of type String` |

`one_time_keyboard` hides the menu only after one of its buttons is pressed,
not after an unrelated typed message, and preserves its buttons. The chat
page's "Reply keyboard" button reopens it. The Go and simulation press APIs
can press a hidden menu. Resize/persistence flags are retained as presentation
hints; the page uses its own compact button layout. `ForceReply` stores its
message ID and placeholder independently of the menu. The browser addresses
the next typed response to that message, and a keyboard press does the same;
the resulting update has `reply_to_message`. A matching reply clears the
outstanding request. Deleting the message that installed the menu, or the one
that asked with `ForceReply`, takes that control away, as TDLib clears a
chat's reply markup together with its message.
These controls are exposed in `ChatView`, not added to Telegram's returned
`Message.reply_markup`, whose public Go type remains the inline keyboard.

See [the simulation press route](sim-api.md#post-simkeyboardpress) and the
[official markup definitions](https://core.telegram.org/bots/api#replykeyboardmarkup).
