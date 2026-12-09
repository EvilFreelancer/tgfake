# The simulation API

The simulation API is the person's side of the chat. A test, a CI job or the chat page uses it to send messages and tap buttons as a user would, to read back what the bot did, to make Telegram fail on purpose and to open Mini Apps. It lives under `/sim/` on the same origin as the [Bot API](bot-api.md), and every route is registered in [`pkg/server/sim.go`](../pkg/server/sim.go). A Go test can reach the same operations through the methods of `server.Server` ([go.md](go.md)).

The examples below assume the command is running on its default address:

```bash
O=http://127.0.0.1:18790
```

## Conventions

Request bodies are JSON objects of at most 1 MB, except `/sim/media` which allows 72 MiB for a base64-encoded upload; no `Content-Type` header is required. Answers are JSON, except the text transcript and the file download. A request that cannot be served is answered with an HTTP error status and an object naming the reason:

```json
{"error":"text is empty"}
```

A body that is not valid JSON is answered `400` with `invalid JSON body: <decoder error>`. A route called with the wrong HTTP method falls through to the Bot API and is answered with its `404 Not Found` envelope.

## Routes

| Method and path | What it does |
|-----------------|--------------|
| `POST /sim/message` | The person sends a text message, a sticker or a dice throw. |
| `POST /sim/message/edit` | Edit an existing incoming message and inject `edited_message`. |
| `POST /sim/reaction` | Inject a `message_reaction` update. |
| `POST /sim/media` | The person sends a file, photo, video or audio message. |
| `POST /sim/inline` | Inject an inline query (requires `--inline`). |
| `GET /sim/inline` | Read queries and the bot's offered results. |
| `POST /sim/inline/choose` | Select an offered result and queue `chosen_inline_result`. |
| `POST /sim/chat/configure` | Configure chat metadata and members. |
| `POST /sim/chat/migrate` | Upgrade a group to a new supergroup and emit both migration service messages. |
| `POST /sim/member` | Inject a member or bot join, leave, or promotion lifecycle event. |
| `POST /sim/join-request` | Inject a `chat_join_request` for approval or decline by the bot. |
| `POST /sim/user/profile` | Configure a user's profile photos. |
| `POST /sim/callback` | The person taps an inline keyboard button. |
| `POST /sim/widget/query` | The person makes a `TelegramWidget.request` in a widget. |
| `GET /sim/widget/answer` | Read whether the bot answered a widget query, and its result. |
| `POST /sim/draft/stop` | The person presses Stop under a streamed draft. |
| `POST /sim/invoice/pay` | The person starts paying an invoice. |
| `POST /sim/invoice/renew` | Take the next charge for a due Stars subscription. |
| `POST /sim/payment` | A payment service message arrives. |
| `GET /sim/outbox` | Every Bot API call the stand answered, oldest first. |
| `GET /sim/outbox/count` | How many Bot API calls the stand answered. |
| `GET /sim/chat/{id}` | The transcript of a chat, as JSON or as text. |
| `GET /sim/file/{id}` | The bytes of any stored incoming or outgoing media. |
| `GET /sim/chats` | The chats the stand knows. |
| `GET /sim/state` | The bot, the update queue, the subscription, the commands, the menu button and the faults. |
| `GET /sim/clock` | Read the server clock. |
| `POST /sim/clock/advance` | Move the server clock by a signed number of seconds. |
| `POST /sim/clock/set` | Set the server clock to a Unix timestamp. |
| `POST /sim/webapp/launch` | The person opens a Mini App. |
| `POST /sim/webapp/data` | Deliver a Mini App's `web_app_data` service message. |
| `POST /sim/webapp/share` | Share a prepared inline message for its designated user. |
| `GET /sim/webapp/theme/{scheme}` | The theme parameters of the light or dark theme. |
| `POST /sim/fault` | Schedule a fault, or clear one. |
| `DELETE /sim/fault` | Clear every fault. |
| `POST /sim/reset` | Forget the chats, the outbox, the faults and the rest of the session. |

## Serverless endpoints

With `--serverless`, the command also serves `POST /api/<name>` for a project's Mini App endpoints. These use the official `Authorization: TMA <base64(initData)>` header and the `{ok,result}` envelope, rather than the simulation API conventions. See [serverless.md](serverless.md#mini-app-endpoints) for input validation, errors and context. Injecting messages and callbacks through `/sim/` delivers them to the project's corresponding handlers; `POST /sim/reset` leaves its SQLite database intact.

## POST /sim/message

The person types a message. It is stored in the chat and becomes the next `message` update a `getUpdates` delivers, provided the bot's `allowed_updates` subscription includes messages at that moment ([bot-api.md](bot-api.md#getupdates)). The message is stored in the transcript either way.

| Field | Type | Default | Meaning |
|-------|------|---------|---------|
| `text` | string | required | The text. A missing or blank text is refused with `400 text is empty`, unless the message carries a `sticker` or a `dice`. |
| `user_id` | integer | `4242` | The person's user id. |
| `username` | string | `alice` for user 4242, else none | The person's username. |
| `first_name` | string | the username with its first letter in upper case, else `Alice` | The person's first name. |
| `chat_type` | string | `private` | `private`, `group` or `supergroup`. It takes effect when the message creates the chat; an existing chat keeps its type. |
| `chat_id` | integer | the user id for a private chat, `-100000000000 - user_id` for a group | The chat. Telegram numbers a private chat with the user's own id, so the default user's private chat is 4242. |
| `chat_title` | string | `Fake group` for a group | The title of a group chat, set when the chat has none yet. |
| `reply_to_message_id` | integer | none | Makes the message a reply to a message of the chat. An id that is not in the chat is ignored. |
| `mention` | boolean | `false` | Puts the bot's `@username` and a space in front of the text, with a `mention` entity: how a group message addresses the bot. |
| `sender_chat` | Chat | none | The group itself for an anonymous administrator, or a linked channel for an automatic post. |
| `is_automatic_forward` | boolean | `false` | Marks a linked-channel post. |
| `forward_origin` | MessageOrigin | none | A forwarded user, hidden user, chat, or channel origin. |
| `entities` | MessageEntity[] | none | Arbitrary incoming entities such as `url`, `text_link`, `mention`, and `custom_emoji`; generated command/mention entities are appended. |
| `sticker` | Sticker | none | Sends a minimal incoming sticker message; `text` may then be empty. |
| `dice` | Dice | none | A throw of an animated emoji, `{"emoji": "🎲", "value": 4}`, with no `text`; see [Dice](#dice). |
| `message_thread_id`, `is_topic_message` | integer, boolean | none, `false` | Marks a message as belonging to a forum topic. |

A text that starts with a command, such as `/start` or `/help@tgfake_bot`, carries a `bot_command` entity at offset 0, which is what makes it a command for every Bot API library.

In a configured group, a sender whose member status is `left` or `kicked`, or a restricted member without `can_send_messages`, is refused with HTTP 403 and a simulation `error`. An expired temporary restriction is cleared before this check.

The answer is the id of the update and the id of the message in its chat, and for a throw the `dice` the bot receives:

```bash
curl -s -X POST $O/sim/message -d '{"text": "hello"}'
```

```json
{"message_id":1,"update_id":1}
```

A message in a group, addressed to the bot:

```bash
curl -s -X POST $O/sim/message -d '{"text": "what time is it?", "chat_type": "group", "mention": true}'
curl -s "$O/sim/chat/-100000004242?format=text"
```

```text
[1] alice: @tgfake_bot what time is it?
```

### Dice

A `dice` makes the message a throw of an animated emoji, delivered the way Telegram delivers one: `message.dice` with the `emoji` and the `value` it landed on, and no `text`. These are the emoji Telegram throws and the values each can land on:

| `emoji` | What it is | `value` |
|---------|------------|---------|
| `🎲` | a die | 1 to 6 |
| `🎯` | darts | 1 to 6 |
| `🎳` | bowling | 1 to 6 |
| `🏀` | a basketball shot | 1 to 5 |
| `⚽` | a football shot | 1 to 5 |
| `🎰` | a slot machine | 1 to 64 |

- `value` is optional: when it is missing, the stand draws one from the emoji's range, and the answer names it. An explicit `0` is not a missing value and is outside every range; an explicit `null` is not an integer and is refused with `400 dice value must be an integer`.
- `emoji` is optional too and defaults to the die, as Telegram's `sendDice` does. One trailing variation selector is dropped, as Telegram drops it: `⚽️` (U+26BD U+FE0F) arrives as `⚽`. Any other spelling is outside the table.
- An emoji outside the table is refused with `400 dice emoji must be one of 🎲 🎯 🎳 🏀 ⚽ 🎰`, and a value outside the emoji's range with `400 dice value of <emoji> must be from 1 to <highest value>`.
- A dice message has no text: a `text`, `mention`, `entities` or `sticker` next to `dice` is refused with `400 a dice message has no text, mention, entities or sticker`.
- With `forward_origin` the throw is a forward. Telegram keeps the value of the original throw on a forward, so the update carries the `dice` as given next to its `forward_origin`. A bot's copy of a throw is a new throw instead. `reply_to_message_id`, `sender_chat` and the forum-topic fields combine with a throw as they do with a text.
- A throw cannot be edited: `POST /sim/message/edit` answers `400 Bad Request: message can't be edited`.

A throw of the slot machine in a group, its value drawn by the stand:

```bash
curl -s -X POST $O/sim/message -d '{"chat_type": "group", "dice": {"emoji": "🎰"}}'
```

```json
{"dice":{"emoji":"🎰","value":35},"message_id":1,"update_id":1}
```

The bot's `getUpdates` carries `"dice":{"emoji":"🎰","value":35}` on the message, and the text transcript shows it as `[1] alice: [dice 🎰 35]`.

## POST /sim/media

Stores incoming bytes and queues a `message` update carrying a file id. The usual user/chat identity fields of `/sim/message` apply, `reply_to_message_id` included; `mention` puts the bot's `@username` in front of the caption. `type` is one of `photo`, `document`, `video`, `audio`, `voice`, `animation`, `video_note`; `data` is base64 and `file_name` defaults to the type. Optional fields are `caption`, `mime_type` (the type the person's client names; detected from the bytes when absent), `media_group_id`, `width`, `height`, `duration` and video-note `length`. A `text` is refused: a media message has a caption instead. A `dice` is refused with `a media message carries no dice`. A caption that starts with a command carries a `bot_command` entity in `caption_entities`, and the mention a `mention` entity. A photo must decode as PNG, JPEG or GIF, its width and height adding up to at most 10000 pixels as on Telegram (checked on the header, before the picture is decoded); its dimensions come from the bytes, and a photo larger than 90 pixels on its long side arrives in two sizes, a 90-pixel JPEG thumbnail first and the photo as sent last, as Telegram lists sizes from the smallest up. Other media keeps the supplied metadata. Limits are 10 MiB for photos, 50 MiB for other files and 1024 characters for a caption, the mention counted. The answer contains `message_id` and `update_id`.

An album is several `/sim/media` calls with the same `media_group_id`, the caption on one of them: Telegram delivers an album as one message per item sharing that id.

```bash
curl -s -X POST $O/sim/media \
  -d '{"type":"document","file_name":"hello.txt","data":"aGVsbG8="}'
```

The bot can download these bytes with `getFile`, then reuse the file id in a send of the same type. The SDK's `api.getFileContent` and `api.getFileStream` use this path.

## Inline queries and selection

`POST /sim/inline` requires `--inline` (`Options.InlineMode`). The body contains `query`, optional `offset`, `chat_type`, `location` and the usual `user_id`, `username`, `first_name`. It queues an `inline_query` and returns `update_id` and `inline_query_id`. The query is not itself a chat message.

`GET /sim/inline` returns `{"queries":[{"query":{...},"answered":true,"results":[...]}]}` in creation order. A query stays unanswered until the bot successfully calls `answerInlineQuery`; results are stored as Bot API objects. Check `answered` when waiting for a handler.

`POST /sim/inline/choose` takes `inline_query_id`, `result_id` and optional `chat_id`, `chat_type`. The default destination is the querying user's private chat. It inserts a user message with `via_bot`, queues `chosen_inline_result` and returns `message_id` and `inline_message_id` (empty unless the result has a keyboard). Selection can be repeated. Unknown queries or results return a simulation error. Supported content and limits are in [bot-api.md](bot-api.md#chats-and-messages).

```bash
curl -s -X POST $O/sim/inline -d '{"query":"hello"}'
curl -s $O/sim/inline
curl -s -X POST $O/sim/inline/choose \
  -d '{"inline_query_id":"1","result_id":"echo","chat_id":4242}'
```

## POST /sim/chat/configure

The body is `{"chat":{...},"members":[...]}` using the Bot API shapes of `ChatFullInfo` and `ChatMember`. `chat.id` must be non-zero and `chat.type` one of `private`, `group`, `supergroup`, `channel`. Additional metadata such as `username`, `description` or `permissions` is returned by `getChat`. Member statuses are `creator`, `administrator`, `member`, `restricted`, `left`, `kicked`; each member needs a user with a positive id. Ids and `until_date` are JSON integers, such as the bot's id from `getMe`, or decimal strings; a fractional number is refused. Omitted required boolean fields default to false. The bot is added as a member unless the list explicitly supplies its status.

Configuration replaces metadata and membership, preserves the transcript and creates no update. It does not reset live pin state: once a live change overrides `pinned_message`, reconfiguring that field does not restore a fixture pin. Incoming messages add a user only if that user has no configured member entry. An invalid configuration changes nothing. The answer is `{"ok":true}`.

```bash
curl -s -X POST $O/sim/chat/configure -d '{"chat":{"id":-100,"type":"supergroup","title":"Test","username":"test_group"},"members":[{"status":"creator","is_anonymous":false,"user":{"id":4242,"is_bot":false,"first_name":"Alice"}},{"status":"administrator","can_manage_topics":true,"user":{"id":7000000001,"is_bot":true}}]}'
```

## Membership and lifecycle injection

`POST /sim/member` accepts `chat_id`, `action` (`join`, `leave` or
`promote`), a Bot API `user`, and optional `invite_link` and administrator
`rights`. Join and leave append the corresponding service message and queue a
`chat_member` update; a transition of the configured bot queues
`my_chat_member`. Promotion changes the member record without a service
message. Bot moderation methods queue the same membership update when the
active `allowed_updates` subscription includes it.

`POST /sim/join-request` accepts `chat_id`, `user`, optional `bio` and
`invite_link`, stores the pending request and queues `chat_join_request`.
`approveChatJoinRequest` consumes it, adds the member and queues
`chat_member`; decline only consumes it. A missing request is refused with
`Bad Request: HIDE_REQUESTER_MISSING`.

`POST /sim/message/edit` accepts `chat_id`, `message_id`, replacement `text`
and optional `entities`, updates the transcript and queues `edited_message`. Editing a pin service message, a forum topic opener or a dice throw returns 400 with `Bad Request: message can't be edited` and queues no update.
`POST /sim/reaction` accepts `chat_id`, `message_id`, `user` or `actor_chat`,
and `old_reaction`/`new_reaction` arrays, then queues `message_reaction`.

`POST /sim/chat/migrate` accepts `chat_id` of a basic group and an unused
`new_chat_id`. It creates the supergroup, copies members and metadata, and
queues the old `migrate_to_chat_id` and new `migrate_from_chat_id` service
messages. The old transcript and its live pins are not copied, and a configured
`pinned_message` of the basic group is dropped rather than carried into the new
supergroup's own message-id space, where it would name an unrelated message.
Later Bot API calls naming the old group receive Telegram's upgrade
error and `parameters.migrate_to_chat_id`.

## POST /sim/user/profile

The body is `{"user":{...},"photos":[[PhotoSize,...],...]}`. The user needs a positive id, and each non-empty photo size array must reference known photo file ids. Dimensions, unique ids and sizes are normalized from stored files. This registers the user and replaces their photo sets for `getUserProfilePhotos`; no update is created. An empty list clears photos. The answer is `{"ok":true}`.

## POST /sim/webapp/data

The usual user/chat fields plus `data` (1-4096 bytes) and `button_text` inject a `message.web_app_data` service message. It has no `text`, and the transcript displays its data separately. The answer is `message_id` and `update_id`. This lets a test simulate `Telegram.WebApp.sendData` without depending on browser bridge events.

## POST /sim/webapp/share

Takes `id` returned by `savePreparedInlineMessage`, `user_id` (default 4242), `chat_id`, `chat_type` (default `private`) and `bot_chat` (default false). The designated user, five-minute fake expiration and allowed destination flags are checked before the message is inserted. Private destinations use `allow_bot_chats` when `bot_chat=true`, otherwise `allow_user_chats`; groups and channels use their corresponding flags. Sharing returns `message_id`, adds a user message with `via_bot` and can be repeated. It creates no incoming message update, like selecting a prepared result in the client.

## POST /sim/callback

The person taps a button of an inline keyboard. The stand mints a callback query id (`cbq-1`, `cbq-2` and so on), which the bot must answer once with `answerCallbackQuery`, and queues a `callback_query` update carrying the tapped message as it is now, `chat_instance` set to the chat id, and the button's `callback_data` as `data`.

| Field | Type | Default | Meaning |
|-------|------|---------|---------|
| `label` | string | none | The visible text of the button. A `✓ ` prefix, which bots put in front of the current choice, is ignored on both sides. |
| `data` | string | none | The `callback_data` to send. With `data` no button is looked up: the tap carries this data for the target message, whether or not one of its buttons has it. |
| `message_id` | integer | the newest message that still has an inline keyboard | The message whose button is tapped. |
| `chat_id` | integer | the user id | The chat. Set it for a group. |
| `user_id` | integer | `4242` | The person tapping. |
| `username` | string | `alice` for user 4242, else none | The person's username. |
| `first_name` | string | `Alice` | The person's first name. |

One of `label` and `data` is required (`400 data or label is required`). A tap that finds nothing to tap is refused with `404` and one of these reasons:

| Error | When |
|-------|------|
| `chat <id> has no messages` | The chat does not exist. |
| `message <id> not found in chat <id>` | `message_id` names a message that is not there or was deleted. |
| `chat <id> has no message with an inline keyboard` | No `message_id` was given and no message of the chat has a keyboard. |
| `message <id> has no button "<label>"` | The target message has no button with that text. |

A label is looked up on the target message only, and should name a callback button: a `url` or `web_app` button found by its label is delivered as a callback query with empty `data`.

```bash
curl -s -X POST $O/sim/callback -d '{"label": "Yes"}'
```

```json
{"callback_query_id":"cbq-1","update_id":2}
```

## POST /sim/widget/query

Makes a data request from a visible widget, as `TelegramWidget.request(data)` does. `data` is required and is 1-64 bytes. The usual `chat_id`, `user_id`, `username` and `first_name` fields have the same defaults as `/sim/callback`; `message_id` selects a widget, defaulting to the newest widget in the chat. `inline_message_id` can address an inline target instead. The target must exist, not be deleted and have been sent with `allow_queries`; a forward must be of a shared widget.

The answer is `{"update_id":1,"widget_query_id":"wq-1"}`. An original queues `widget_query` with the user, data, `type: {"type":"data"}`, chat and message coordinates, and `widget_id` when shared. A forward of a shared widget queues `shared_widget_query` with only the user, data, type and `widget_id`. A missing target, a forbidden request and invalid data are refused; the query consumes no update id.

```bash
curl -s -X POST $O/sim/widget/query -d '{"chat_id":4242,"message_id":1,"data":"refresh"}'
curl -s "$O/bot123:TEST/getUpdates?timeout=0"
curl -s -X POST $O/bot123:TEST/answerWidgetQuery \
  -d 'widget_query_id=wq-1' --data-urlencode 'data={"price":5.47}'
```

The bot calls `answerWidgetQuery` once. Its optional answer is at most 1024 bytes and does not edit widget state; use `editMessageWidgetData` or `editSharedWidgetData` for that.

## GET /sim/widget/answer

`GET /sim/widget/answer?id=wq-1` answers `{"answered":false,"result":null}` while the bot has not answered, then `{"answered":true,"result":"..."}`. An answer without data has a null result. An unknown or reset query is `404 {"error":"widget query not found"}`. The chat page polls this route to settle the requesting widget's Promise after 15 seconds at the latest. Go tests can instead call `Server.WidgetAnswer`.

## POST /sim/draft/stop

The person presses the Stop button the bot put under a draft by streaming it with `can_stop=true`. The stand queues a `stopped_message_generation` update with the chat, the draft's `message_thread_id` when it had one, and its `draft_id`, provided the bot's `allowed_updates` subscription includes that kind at that moment ([bot-api.md](bot-api.md#getupdates)). The draft leaves the chat unless its latest revision set `keep_on_stop=true`; then it stays without the Stop button.

| Field | Type | Default | Meaning |
|-------|------|---------|---------|
| `draft_id` | integer | the newest live draft of the chat that shows a Stop button | The draft whose Stop button is pressed. |
| `chat_id` | integer | `4242` | The private chat of the draft. |

A press that finds nothing to press is refused with `404` and one of these reasons:

| Error | When |
|-------|------|
| `chat <id> has no draft with a Stop button` | No `draft_id` was given and no live draft of the chat shows the button. |
| `draft <id> not found in chat <id>` | `draft_id` names a draft that is not there or has expired. |
| `draft <id> in chat <id> shows no Stop button` | The draft's latest revision did not set `can_stop`. |

```bash
curl -s -X POST $O/sim/draft/stop -d '{"draft_id": -1}'
```

```json
{"update_id":3}
```

## POST /sim/invoice/pay

The person starts paying an invoice message or a link created by `createInvoiceLink`. The stand queues a `pre_checkout_query` carrying the currency, the total and the payload of that invoice, provided the bot's `allowed_updates` subscription includes `pre_checkout_query` at that moment ([bot-api.md](bot-api.md#getupdates)). No money moves yet: the charge follows only if the bot confirms with `answerPreCheckoutQuery` ([bot-api.md](bot-api.md#payments)).

| Field | Type | Default | Meaning |
|-------|------|---------|---------|
| `message_id` | integer | the newest message of the chat carrying an invoice | The invoice being paid. |
| `invoice_link` | string | absent | A link from this stand. Omit `message_id` and use the buyer's private chat. |
| `chat_id` | integer | `4242` | The chat of the invoice. |
| `user_id` | integer | `4242` | The person paying. |
| `username`, `first_name` | string | `alice` / `Alice` | The identity of the person paying. |

A press that finds no invoice is refused with `404` and one of these reasons:

| Error | When |
|-------|------|
| `chat <id> has no messages` | The chat does not exist. |
| `message <id> not found in chat <id>` | `message_id` names a message that is not there, was deleted, or carries no invoice. |
| `chat <id> has no message with an invoice` | No `message_id` was given and no message of the chat carries an invoice. |

```bash
curl -s -X POST $O/sim/invoice/pay -d '{"chat_id": 4242}'
```

```json
{"update_id":3,"pre_checkout_query_id":"pcq-1"}
```

An unknown or retired link returns `404`. The buyer's chat can be created by settlement.

## POST /sim/invoice/renew

Pass the subscription's initial `telegram_payment_charge_id` to take its next recurring charge. Use `POST /sim/clock/advance` to reach the end of the paid period. Renewal returns `update_id` and `message_id` and delivers a `successful_payment` with a new charge ID, `is_recurring` and the next expiration. It does not send another pre-checkout query. An unknown subscription returns `404`; a charge attempted early, after cancellation, or after refund of the initial charge returns `409`.

## POST /sim/payment

A payment service message arrives without a pre-checkout this stand watched: a charge taken elsewhere, or a charge returned. It is stored in the chat and queued as a `message` update.

For a bot-initiated refund, call [`refundStarPayment`](bot-api.md#payments) with the original charge ID and payer. An injected Stars refund also records that the charge has already been refunded.

| Field | Type | Default | Meaning |
|-------|------|---------|---------|
| `kind` | string | `successful` | `successful` or `refunded`. |
| `chat_id` | integer | `4242` | The chat of the invoice. |
| `user_id`, `username`, `first_name` | string/integer | `4242` / `alice` / `Alice` | The person who paid. |
| `currency` | string | the newest invoice's, else `XTR` | The currency of the charge. |
| `total_amount` | integer | the newest invoice's total, else 0 | The charge, in the smallest units of the currency. |
| `invoice_payload` | string | the newest invoice's payload, else empty | The payload the bot gave `sendInvoice`. |
| `telegram_payment_charge_id` | string | `charge-N` | The charge id. A refund cannot be delivered without one. |
| `provider_payment_charge_id` | string | `provider-charge-N` | The provider's charge id. |

A delivery that cannot be made is refused with `400` or `404` and one of these reasons:

| Error | When |
|-------|------|
| `kind is successful or refunded` (400) | `kind` is neither of the two. |
| `telegram_payment_charge_id is required for a refund` (400) | A `refunded` payment arrived with no charge id to return. |
| `chat <id> has no messages` (404) | The chat does not exist. |

```bash
curl -s -X POST $O/sim/payment -d '{"chat_id": 4242, "kind": "refunded", "telegram_payment_charge_id": "charge-1"}'
```

```json
{"update_id":4,"message_id":2}
```

## GET /sim/outbox

Every Bot API call that named a method, refused calls included, oldest first:

| Query parameter | Meaning |
|-----------------|---------|
| `method` | Only calls of this method, compared without regard to case. |
| `since` | Only calls whose `seq` is greater than this. |

Each call carries `seq` (numbered from 1), `at` (when it was answered), `method` (as the bot spelled it), `params` (the first value of every parameter as a string; an upload is recorded as `<file name> (<size> bytes)`), `status` (the HTTP status) and `response` (the JSON the bot received):

```bash
curl -s "$O/sim/outbox?method=sendMessage"
```

```json
{"calls":[{"seq":4,"at":"2026-10-07T18:04:58.289443257+03:00","method":"sendMessage","params":{"chat_id":"4242","text":"You said: hello"},"status":200,"response":{"ok":true,"result":{"message_id":2,"from":{"id":7000000001,"is_bot":true,"first_name":"tgfake","username":"tgfake_bot"},"chat":{"id":4242,"type":"private","first_name":"Alice","username":"alice"},"date":1791385498,"text":"You said: hello"}}}]}
```

A call is recorded when the stand answers it, so a `getUpdates` held open appears only once it returns, after at most `--poll-max`. `seq` starts again at 1 after `POST /sim/reset`, so a reader that follows the outbox with `since` resets its cursor too.

## GET /sim/outbox/count

The number of calls in the outbox, optionally of one `method` (`since` is not read here):

```bash
curl -s "$O/sim/outbox/count?method=sendMessage"
```

```json
{"count":1}
```

## GET /sim/chat/{id}

The transcript of one chat. `{id}` is the chat id, negative for a group; anything that is not an integer is refused with `400 chat id must be an integer`. A chat the stand has never seen is answered as an empty one.

```bash
curl -s $O/sim/chat/4242
```

```json
{"chat_id":4242,"type":"private","typing":false,"messages":[{"message_id":1,"from":"user","username":"alice","text":"hello","edited":false,"deleted":false,"rich":false},{"message_id":2,"from":"bot","text":"Pick one","edited":false,"deleted":false,"rich":false,"keyboard":[[{"text":"Yes","callback_data":"yes"},{"text":"No","callback_data":"no"}]]}],"drafts":[],"callbacks":[{"id":"cbq-1","text":"Done"}],"menu_button":{"type":"commands"}}
```

| Field | Meaning |
|-------|---------|
| `chat_id`, `type`, `title` | The chat; `title` only for a group. |
| `typing` | Whether "typing…" shows: a `sendChatAction` came less than 5 seconds ago. |
| `messages` | Every message in order, deleted ones included. |
| `drafts` | The rich-message drafts still alive, by `draft_id`: `draft_id`, `markdown`, `updated_at`, `revisions`, and `can_stop` and `keep_on_stop` when the latest revision set them. |
| `callbacks` | Every `answerCallbackQuery` for a tap in this chat: `id`, `text`, `show_alert`. |
| `menu_button` | The menu button the chat shows: its own, else the bot's ([mini-apps.md](mini-apps.md#the-menu-button)). |

A message has `message_id`; `from`, which is `bot` or `user`; `username` for the person's messages; `text`; `caption`; `photo` or `document` with `file_id`, `name`, `mime_type`, `size` and, for a photo, `width` and `height`; `parse_mode` as the bot sent it; `reply_to_message_id`; `pinned_message_id` for the service message a pin posts; `dice` with `emoji` and `value` for a throw; `message_thread_id` and `is_topic_message` for a message in a forum topic; `forum_topic_created` with `name`, `icon_color` and optional `icon_custom_emoji_id` on a topic creation message; the flags `edited`, `deleted` and `rich`; and `keyboard`, the rows of inline buttons. To find posts in a topic, match their `message_thread_id` to the creation message's `message_id`. A message of the payment flow carries `invoice`, `successful_payment` or `refunded_payment`. A widget message carries `widget` with its HTML, optional shared `id`, size anchors and current `public_data`/`chat_data`; `widget_allow_queries` and `widget_forward` tell the chat page whether and how it may request, and `show_caption_above_media` places its caption. These are the shapes of [`pkg/botapi`](../pkg/botapi/types.go).

### The text format

A rename service message exposes `new_chat_title` in the JSON transcript. The text transcript renders its content as `[chat title changed: <title>]`.

With `?format=text` the answer is `text/plain`, the same transcript as lines a shell script can grep ([`ChatView.Text`](../pkg/server/chat.go)):

```bash
curl -s "$O/sim/chat/4242?format=text"
```

```text
[1] alice: hello
[2] bot: Pick one
    [Yes] [No]
[3] bot: [photo chart.png 640x480] Weekly numbers
[4] bot: [document report.pdf]
[5] bot: first line
    second line
draft 7 (rev 2): partial answer
typing…
```

- Each message that is not deleted is one line, `[<message_id>] <who>: <text>`, where `<who>` is `bot`, the person's username, or `user` for a person with none.
- A photo is shown as `[photo <file name> <width>x<height>]` and a document as `[document <file name>]`, each followed by its caption when it has one.
- A widget is `[widget] <caption>`, or `[widget shared <widget_id>] <caption>` for a shared widget; the caption is omitted when there is none.
- An invoice is shown as `[invoice <title> <total> <currency>] <description>`, a payment as `[payment <total> <currency>] <payload>` and a refund as `[refund <total> <currency>] <payload>`, the total in the smallest units of the currency.
- The service message a pin posts is shown as `[pinned #<message_id>]`, the id of the message it quotes.
- A dice throw is shown as `[dice <emoji> <value>]`.
- The lines after the first of a multi-line text or caption are indented by four spaces.
- Each row of a message's inline keyboard follows it on a line of its own: four spaces, then `[<button text>]` for each button, separated by spaces.
- After the messages comes one line per live draft, `draft <draft_id> (rev <revisions>): <markdown>`, followed by a line `    [Stop]` when the draft shows a Stop button.
- The last line is `typing…` while the chat shows typing.

## GET /sim/file/{id}

The bytes stored by any media send or `/sim/media` under a `file_id` such as `file_1`, with the content type detected at upload. An unknown id is answered `404 no such file`. Bot libraries use the authenticated `/file/bot<token>/<file_path>` returned by `getFile`; this simulation route needs no token.

```bash
curl -s -o photo.png $O/sim/file/file_1
```

## GET /sim/chats

The chats the stand knows, by chat id. `title` is `@<username>` of the person for a private chat the person has written in, the chat's title for a group, and `messages` counts every stored message, deleted ones included:

```json
{"chats":[{"chat_id":-100000004242,"type":"group","title":"Fake group","messages":1},{"chat_id":4242,"type":"private","title":"@alice","messages":8}]}
```

## GET /sim/state

A summary of the stand:

```json
{"allowed_updates":null,"bot":{"can_join_groups":true,"can_read_all_group_messages":false,"first_name":"tgfake","id":7000000001,"is_bot":true,"supports_inline_queries":false,"username":"tgfake_bot"},"calls":3,"command_lists":[],"commands":[],"faults":[],"menu_button":{"type":"commands"},"next_update_id":2,"pending_updates":0}
```

| Field | Meaning |
|-------|---------|
| `bot` | What `getMe` answers. |
| `pending_updates` | Updates queued and not yet confirmed by a poll's `offset`. |
| `next_update_id` | The id the next update will get. |
| `allowed_updates` | The subscription in force; `null` means every kind. |
| `commands` | The default-scope list with no language, `[]` before any `setMyCommands`. |
| `command_lists` | Every list the bot registered, as `{scope, language_code, commands}`, ordered by scope then language. |
| `menu_button` | The bot's own menu button. |
| `faults` | The faults still scheduled. |
| `calls` | The number of calls in the outbox. |

`GET /sim/state` answers as soon as the server is listening, which makes it the readiness check: the GitHub Action polls it after starting the command.

## POST /sim/webapp/launch

The person opens a Mini App, from a `web_app` button (`url` given) or from the chat's menu button (`url` omitted). The answer is the address the client loads, with the launch parameters in its fragment and launch data signed with the bot's token. The fields, the answer and the errors are described in [mini-apps.md](mini-apps.md#launches).

```bash
curl -s -X POST $O/sim/webapp/launch -d '{"url": "https://app.example.com/", "start_param": "abc"}'
```

## GET /sim/webapp/theme/{scheme}

The theme parameters a Telegram client hands a Mini App for `light` or `dark`, the same map a launch carries ([mini-apps.md](mini-apps.md#theme-parameters)). Any other scheme is refused with `400 scheme is light or dark`.

```bash
curl -s $O/sim/webapp/theme/light
```

## Faults

A fault makes the stand answer a Bot API method with an error, the way Telegram does on a bad request, under flood control or during an outage. The stand checks faults after token validation, query and body parsing, and chat migration, but before dispatching the method. If parsing fails or the chat has migrated, the call does not consume a fault: even a `times: 1` fault remains scheduled for the next eligible call. A fault can match any method name, including one the stand does not implement.

### POST /sim/fault

The body is a fault:

| Field | Type | Default | Meaning |
|-------|------|---------|---------|
| `method` | string | `*` | The Bot API method, compared without regard to case, or `*` for every method. |
| `code` | integer | `500` | The HTTP status and the `error_code`. |
| `description` | string | derived from `code` | The error text. |
| `retry_after` | integer | none | Fills `parameters.retry_after`, as a 429 carries it. |
| `times` | integer | `0` | How many calls the fault answers before it clears itself; zero or less keeps it until it is cleared. |
| `contains` | string | none | Narrows the fault to calls one of whose parameter values contains this text. A call that does not match passes and is not counted. |
| `clear` | boolean | `false` | Instead of scheduling, remove the fault of `method` (an empty `method` or `*` removes the catch-all). |

The descriptions derived from `code`:

| `code` | `description` |
|--------|---------------|
| 400 | `Bad Request` |
| 401 | `Unauthorized` |
| 403 | `Forbidden: bot was blocked by the user` |
| 404 | `Not Found` |
| 429 | `Too Many Requests: retry after <retry_after>`, or `Too Many Requests` without `retry_after` |
| 502 | `Bad Gateway` |
| any other | `Internal Server Error` |

One fault is kept per method, the newest replacing the older. A call is matched against the fault of its own method first and the catch-all `*` second, so a method fault whose `contains` does not match lets the catch-all answer. The answer lists the faults still scheduled, in no particular order:

```bash
curl -s -X POST $O/sim/fault -d '{"method": "sendMessage", "code": 429, "retry_after": 3, "times": 1}'
```

```json
{"faults":[{"method":"sendmessage","code":429,"description":"Too Many Requests: retry after 3","retry_after":3,"times":1}],"ok":true}
```

The next `sendMessage` is answered with HTTP 429:

```json
{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 3","parameters":{"retry_after":3}}
```

A fault for one kind of content only, here Telegram refusing an HTML entity it cannot parse:

```bash
curl -s -X POST $O/sim/fault -d '{"method": "sendMessage", "code": 400, "description": "Bad Request: can'"'"'t parse entities", "contains": "<b>"}'
```

Removing one fault, then every fault:

```bash
curl -s -X POST $O/sim/fault -d '{"method": "sendMessage", "clear": true}'
curl -s -X DELETE $O/sim/fault
```

`DELETE /sim/fault` answers `{"ok":true}`.

## POST /sim/reset

Starts a new session without restarting the command. It answers `{"ok":true}` and forgets:

- the queued updates;
- the chats, with their messages, drafts, callback answers and typing state;
- the outbox, whose `seq` starts again at 1;
- the faults;
- the commands set with `setMyCommands`, every scope and language included;
- the callback queries (an answer to a query minted before the reset is refused, and numbering starts again at `cbq-1`);
- the pre-checkout queries (an answer to a query minted before the reset is refused; their numbering goes on, so a new query never takes an old id);
- the uploaded files (numbering starts again at `file_1`);
- the menu buttons, the bot's and the chats'.
- configured chat members/metadata, profile photos, inline queries/results, inline edit targets, prepared messages and issued Mini App query ids;
- shared widgets and pending/answered widget queries.

Update ids keep growing: a bot that is polling remembers the last id it confirmed and would drop anything numbered below it. The `allowed_updates` subscription, configured webhook and signing token stay. Inline/prepared, shared-widget and widget-query id counters also keep growing to avoid collisions with retained client ids. A Serverless project's database is not reset.

The simulation clock also stays unchanged across reset.

```bash
curl -s -X POST $O/sim/reset
```

## Simulation clock

`GET /sim/clock` returns `{"unix":1760000000,"time":"2025-10-09T08:53:20Z"}`. `POST /sim/clock/advance` accepts `{"seconds":3600}` (negative values move it backwards), and `POST /sim/clock/set` accepts `{"unix":1760000000}`. Message and call dates, temporary moderation expiry, drafts, typing, prepared messages, webhooks and Mini App signing use this clock. Long-poll and network-delay waits remain real durations, so advancing time never blocks an HTTP request.

In-process tests can set `Options.Now` to provide a deterministic base clock. With no option, the clock follows real time; advance/set apply an offset to it.

## Recipes

### Wait for the bot's answer

The bot answers asynchronously. Count its calls before the person speaks, then poll the count until it grows. Before the first message, wait until the bot has polled at least once so you know it is running. A poll reaches the outbox when it is answered, so start the stand with a short `--poll-max`, such as `1s` as `bot-e2e.sh` does; with the default 30 s the first poll of an idle bot is recorded only after 30 seconds.

```bash
count() { curl -s "$O/sim/outbox/count?method=$1" | tr -dc '0-9'; }

until [ "$(count getUpdates)" -ge 1 ]; do sleep 0.1; done

before="$(count sendMessage)"
curl -s -X POST $O/sim/message -d '{"text": "hello"}' > /dev/null
for _ in $(seq 1 100); do
  [ "$(count sendMessage)" -gt "$before" ] && break
  sleep 0.1
done
curl -s "$O/sim/chat/4242?format=text"
```

Grepping the text transcript in the same loop works as well, as [`examples/shell/bot-e2e.sh`](../examples/shell/bot-e2e.sh) does.

### Tap a button by its label

```bash
curl -s -X POST $O/sim/message -d '{"text": "/start"}' > /dev/null
# ... wait until the transcript shows the keyboard ...
curl -s -X POST $O/sim/callback -d '{"label": "Ping"}'
curl -s "$O/sim/chat/4242" | grep -o '"callbacks":\[[^]]*\]'
```

The tap targets the newest message with a keyboard; give `message_id` to tap an older one. The `callbacks` of the chat show whether and how the bot answered the query.

### Simulate flood control

Answer the bot's next `sendMessage` with a 429 and check that it retries after `retry_after`:

```bash
curl -s -X POST $O/sim/fault -d '{"method": "sendMessage", "code": 429, "retry_after": 2, "times": 1}' > /dev/null
curl -s -X POST $O/sim/message -d '{"text": "under flood control"}' > /dev/null
sleep 3
curl -s "$O/sim/outbox?method=sendMessage" | grep -o '"status":[0-9]*'
```

A bot that retries shows a 429 followed by a 200; one that gives up shows the 429 alone and the transcript lacks the answer.

### Simulate an outage

Make every method fail, including `getUpdates`, then bring Telegram back:

```bash
curl -s -X POST $O/sim/fault -d '{"method": "*", "code": 502}' > /dev/null
sleep 5
curl -s -X DELETE $O/sim/fault > /dev/null
curl -s -X POST $O/sim/message -d '{"text": "are you back?"}' > /dev/null
```

The outbox shows how often the bot polled during the outage, which is how its back-off can be checked, and the transcript shows whether it recovered. A fault with `times` ends an outage on its own after that many calls.

## POST /sim/keyboard/press

Press an ordinary text button of the chat's current reply keyboard. This
creates a `message` update, with the selected user's identity, rather than a
`callback_query`. Fields are `chat_id`, `user_id`, `username`, `first_name`,
`row` and `column`; identity defaults match `/sim/message`. Indices start at
zero. The chat's history and update queue remain unchanged if there is no
active keyboard or the position is out of range (404 with `error`).

```bash
curl -s -X POST "$O/sim/keyboard/press" \
  -d '{"chat_id":4242,"user_id":77,"username":"bob","row":0,"column":1}'
```

The response is `{update_id, message_id}`. A press hides a one-time menu and,
when ForceReply is outstanding, sends the button text as a reply to its
message and clears that request. A hidden one-time menu is still active and
can be pressed again; a removed menu cannot. `/sim/callback` is exclusively
for inline keyboards. `ChatView` exposes `reply_keyboard`, `keyboard_hidden`
and `force_reply` (markup plus `message_id`). Message views retain their own
`reply_keyboard`, `remove_keyboard` and `force_reply` for inspection. Ordinary
typed responses use `/sim/message` with `reply_to_message_id`; ForceReply does
not automatically rewrite API inputs. The browser chooses that ID for the next
typed response.

Only text buttons are simulated. Special KeyboardButton actions are ignored;
use text-only keyboards in tests. `selective` is preserved but the current
menu, hidden flag and outstanding ForceReply are chat-wide, including groups.
`/sim/reset` removes all these chat controls, and the bot's deletion of the message that installed the menu or asked with ForceReply removes that control. Returned views are snapshots.

## Addressed network faults

Existing `/sim/fault` payloads retain their behavior. New fields are additive:

| Field | Default | Meaning |
|-------|---------|---------|
| `chat_id` | 0 | Exact numeric chat ID for Bot API parameters. Zero matches any chat. |
| `target` | empty | Empty targets Bot API methods. `file` targets authenticated `/file/bot<token>/...` downloads only. |
| `path` | empty | Exact relative download path, such as `photo/file-1`; empty matches any file. |
| `delay_ms` | 0 | Delay in milliseconds, cancellable by the client or `Server.Close`. |
| `disconnect` | false | Abort the HTTP connection/stream without a response. |
| `after_apply` | false | Run the operation before delaying or losing its response. |

For a delay-only or disconnect rule, omit `code` to continue the operation or
abort it as requested. A legacy rule without network fields and without `code`
still defaults to 500. With an explicit code, a pre-apply delay is followed by
that HTTP error. `after_apply` uses only delay/disconnect, ignoring `code`;
validation errors still return normally and are never marked applied.

```json
{"method":"sendMessage","chat_id":111,"code":403}
```

```json
{"target":"file","path":"photo/file-1","disconnect":true,"times":1}
```

```json
{"method":"sendMessage","chat_id":111,"disconnect":true,"after_apply":true,"times":1}
```

Token/path parsing runs before fault matching. Bot faults are chosen after
authentication and parameter parsing, before method validation; exact method
wins over `*`, with all specified chat/contains filters ANDed. There remains
one rule per method, newest wins. File rules have their own single slot,
independent of the Bot API catch-all; file authentication and existence checks
run first. For files, `contains` searches `path` and `file_id`. File download
URLs do not identify a chat, so `chat_id` cannot match them. A rule that could never fire is refused with 400 and `error` and nothing is scheduled: a `target` other than empty or `file`, `chat_id` on a file rule, or `path` on a Bot API rule. Read-only
simulation file previews are unaffected. Clear a file rule with
`{"target":"file","clear":true}` or `ClearFault("file:*")`; DELETE clears all.

Matched rules are reserved/count down before delay, including cancelled
attempts. No mutex is held while waiting. Delays of different chats are
independent. A pre-apply fault changes no chat state. `after_apply` explicitly
permits an ambiguous outcome: `sendMessage` is in history although the caller
gets a network error. Retrying it can create a duplicate; no exactly-once
semantics are implied. A download is read-only; "applied" means it reached
the successful read path.

Outbox calls add `fault`, `applied` and `response_sent`. Status 0 and response
null mean no response was written after a disconnect/cancel. A successful
write only means Go accepted the write, not proof the remote client received
it. Faulted downloads are logged as method `file` without binary bytes.
Unfaulted downloads retain their existing behavior and are not added to the
Bot API outbox. A rule's delay includes cancelled attempts in diagnostics.

## LLM diagnostics

With `--llm`, `/sim/llm/log`, `/sim/llm/script` and `/sim/llm/reset` expose the
independent scripted model's journal, configuration and cursor reset. See
[scripted-model.md](scripted-model.md#journal-and-reset) for methods and fields.
The command's `/sim/reset` resets both components while preserving Telegram's
monotonically increasing update IDs.
