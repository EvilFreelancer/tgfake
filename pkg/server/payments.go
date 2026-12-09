package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/EvilFreelancer/tgfake/pkg/botapi"
)

// Payments are the invoice a bot sends and the charge Telegram reports back.
// The stand models invoices, pre-checkout queries and the service messages for
// the resulting charges and refunds. Provider and shipping details are outside
// this simulation.
//
//	sendInvoice               a Message with an Invoice
//	answerPreCheckoutQuery    one answer per query, as for a callback
//	refundStarPayment         one refund per successful Stars charge
//	pre_checkout_query        an update of its own kind
//	successful_payment        a service message in the chat
//	refunded_payment          a service message in the chat

// xtrCurrency is the code of Telegram Stars, and amountMax the largest
// amount, in the smallest units of a currency, Telegram takes in a price.
const (
	xtrCurrency = "XTR"
	amountMax   = 999_999_999_999
)

// What Telegram keeps of an invoice: a title is cut to 64 characters and a
// description to 255, while a payload past 128 bytes is refused.
const (
	invoiceTitleMax       = 64
	invoiceDescriptionMax = 255
	invoicePayloadMax     = 128 // bytes
)

// preCheckout is one pre_checkout_query the stand issued and has not yet seen
// answered. A query takes exactly one answer, like a callback query: the
// stand forgets it once answered.
type preCheckout struct {
	chat               int64
	query              botapi.PreCheckoutQuery
	subscriptionPeriod int64
}

type starCharge struct {
	chatID   int64
	buyer    botapi.User
	payment  *botapi.SuccessfulPayment
	refunded bool
}

func (s *Server) sendInvoice(w http.ResponseWriter, method string, params url.Values) {
	chatID, ok := chatIDOf(params)
	if !ok {
		s.writeError(w, method, params, 400, "Bad Request: chat_id is empty", 0)
		return
	}
	invoice, problem := readInvoice(params)
	markup := (*botapi.InlineKeyboardMarkup)(nil)
	if problem == "" {
		markup, problem = parseKeyboard(params.Get("reply_markup"))
	}
	if problem == "" {
		s.mu.Lock()
		chatType := s.chatTypeLocked(chatID)
		s.mu.Unlock()
		problem = validateKeyboard(markup, chatType, true)
	}
	if problem == "" {
		problem = invoiceKeyboardProblem(markup)
	}
	// An invoice takes no reply keyboard, removal or ForceReply: the markup
	// is then not an inline keyboard with a Pay button, and api.telegram.org
	// answers so.
	if keyboard, remove, force := replyControls(params.Get("reply_markup")); problem == "" && (keyboard != nil || remove != nil || force != nil) {
		problem = "Bad Request: REPLY_MARKUP_BUY_EMPTY"
	}
	if problem != "" {
		s.writeError(w, method, params, 400, problem, 0)
		return
	}
	s.mu.Lock()
	chat := s.ensureChatLocked(chatID, "", "", nil)
	quoted, problem := replyTargetLocked(chat, params)
	if problem != "" {
		s.mu.Unlock()
		s.writeError(w, method, params, 400, problem, 0)
		return
	}
	if markup == nil {
		markup = &botapi.InlineKeyboardMarkup{InlineKeyboard: [][]botapi.InlineKeyboardButton{{{Text: payLabel(invoice.Currency, invoice.TotalAmount), Pay: true}}}}
	}
	msg := &botapi.Message{
		From:                s.botUser(),
		Chat:                chat.wire(),
		Date:                s.now().Unix(),
		ReplyToMessage:      quoted,
		ReplyMarkup:         markup,
		Invoice:             &invoice,
		HasProtectedContent: truthy(params.Get("protect_content")),
	}
	stored := chat.appendLocked(msg, true, "", false)
	stored.invoicePayload = params.Get("payload")
	result := stored.clone()
	s.mu.Unlock()
	s.writeResult(w, method, params, result)
}

func readInvoice(params url.Values) (botapi.Invoice, string) {
	if problem := invoiceFieldProblem(params); problem != "" {
		return botapi.Invoice{}, problem
	}
	prices, problem := parsePrices(params.Get("prices"))
	if problem != "" {
		return botapi.Invoice{}, problem
	}
	if problem := invoiceLimitProblem(params, prices); problem != "" {
		return botapi.Invoice{}, problem
	}
	invoice := botapi.Invoice{
		Title:          cutRunes(params.Get("title"), invoiceTitleMax),
		Description:    cutRunes(params.Get("description"), invoiceDescriptionMax),
		StartParameter: params.Get("start_parameter"),
		Currency:       params.Get("currency"),
	}
	for _, price := range prices {
		invoice.TotalAmount += price.Amount
	}
	return invoice, ""
}

// payLabel is the text of the Pay button Telegram puts on an invoice sent
// without a keyboard. Telegram writes it in a language of its choosing (seen
// live as "Заплатить ⭐️1"); the stand writes English: "Pay ⭐️150" for Stars,
// otherwise the total scaled by the currency's exponent and its code, "Pay
// 1.50 USD". A bot finds the button by its pay field, not by this text.
func payLabel(currency string, total int64) string {
	if currency == xtrCurrency {
		return "Pay ⭐️" + strconv.FormatInt(total, 10)
	}
	exp := currencyExponent(currency)
	amount := strconv.FormatInt(total, 10)
	if exp > 0 {
		amount = fmt.Sprintf("%0*d", exp+1, total)
		amount = amount[:len(amount)-exp] + "." + amount[len(amount)-exp:]
	}
	return "Pay " + amount + " " + currency
}

// currencyExponent is the number of digits after the point in a currency's
// amounts, from Telegram's currencies.json
// (https://core.telegram.org/bots/payments/currencies.json): 2 for all but
// these few.
func currencyExponent(currency string) int {
	switch currency {
	case "CLP", "ISK", "JPY", "KRW", "PYG", "UGX", "VND":
		return 0
	case "BHD", "IQD", "JOD":
		return 3
	}
	return 2
}

// invoiceRequired are the parameters of sendInvoice the Bot API server
// refuses to go without, in the order it reads them.
var invoiceRequired = []string{"title", "description", "payload", "currency", "prices"}

// invoiceFieldProblem refuses an invoice the Bot API server does not read: a
// required parameter with nothing in it, or a payload that is not UTF-8. It
// returns the description, or "" for an invoice the stand takes.
func invoiceFieldProblem(params url.Values) string {
	for _, name := range invoiceRequired {
		if params.Get(name) == "" {
			return `Bad Request: parameter "` + name + `" is required`
		}
		if name == "payload" && !utf8.ValidString(params.Get(name)) {
			return "Bad Request: the payload must be encoded in UTF-8"
		}
	}
	return ""
}

// invoiceLimitProblem refuses an invoice Telegram refuses once it has read
// it: a title of nothing but spaces, a payload past 128 bytes, a currency
// other than Telegram Stars with no payment provider, and an invoice in Stars
// whose prices are not exactly one item.
func invoiceLimitProblem(params url.Values, prices []botapi.LabeledPrice) string {
	switch {
	case strings.TrimSpace(params.Get("title")) == "":
		return "Bad Request: INVOICE_TITLE_INVALID"
	case len(params.Get("payload")) > invoicePayloadMax:
		return "Bad Request: INVOICE_PAYLOAD_INVALID"
	case params.Get("currency") != xtrCurrency && params.Get("provider_token") == "":
		return "Bad Request: PAYMENT_PROVIDER_INVALID"
	case params.Get("currency") == xtrCurrency && len(prices) != 1:
		return "Bad Request: STARS_INVOICE_INVALID"
	}
	return ""
}

// cutRunes keeps the first max characters of text, the way Telegram cuts an
// invoice's title and description instead of refusing them.
func cutRunes(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}

// parsePrices reads the prices of an invoice the way the Bot API server and
// Telegram read them: a JSON array of LabeledPrice objects, each with a
// non-empty label and an integer amount (a number or a string of digits).
// A single amount may be negative, a discount, but the total has to be
// positive. It returns the prices and the description of the refusal, if any.
func parsePrices(raw string) ([]botapi.LabeledPrice, string) {
	if !json.Valid([]byte(raw)) {
		return nil, "Bad Request: can't parse prices JSON object"
	}
	var items []json.RawMessage
	if json.Unmarshal([]byte(raw), &items) != nil {
		return nil, "Bad Request: expected an Array of LabeledPrice"
	}
	prices := make([]botapi.LabeledPrice, 0, len(items))
	for _, item := range items {
		var fields map[string]json.RawMessage
		if json.Unmarshal(item, &fields) != nil || fields == nil {
			return nil, "Bad Request: can't parse LabeledPrice: LabeledPrice must be an Object"
		}
		label, problem := jsonStringField(fields, "label")
		if problem == "" && label == "" {
			problem = "LabeledPrice label must be non-empty"
		}
		if problem != "" {
			return nil, "Bad Request: can't parse LabeledPrice: " + problem
		}
		amount, problem := jsonIntegerField(fields, "amount")
		if problem != "" {
			return nil, "Bad Request: can't parse LabeledPrice: " + problem
		}
		prices = append(prices, botapi.LabeledPrice{Label: label, Amount: amount})
	}
	if len(prices) == 0 {
		return nil, "Bad Request: there must be at least one price part"
	}
	var total int64
	for _, p := range prices {
		if p.Amount < -amountMax || p.Amount > amountMax {
			return nil, "Bad Request: too big amount of the currency specified"
		}
		total += p.Amount
	}
	if total <= 0 {
		return nil, "Bad Request: total price must be positive"
	}
	if total > amountMax {
		return nil, "Bad Request: total price is too big"
	}
	return prices, ""
}

// invoiceKeyboardProblem refuses a keyboard Telegram would not put under an
// invoice: Telegram shows a Pay button of its own when there is no keyboard,
// and a keyboard has to lead with one - REPLY_MARKUP_BUY_EMPTY when it has
// none, BUTTON_POS_INVALID when it has one elsewhere.
func invoiceKeyboardProblem(markup *botapi.InlineKeyboardMarkup) string {
	if markup == nil || len(markup.InlineKeyboard) == 0 {
		return ""
	}
	if first := markup.InlineKeyboard[0]; len(first) > 0 && first[0].Pay {
		return ""
	}
	for _, row := range markup.InlineKeyboard {
		for _, b := range row {
			if b.Pay {
				return "Bad Request: BUTTON_POS_INVALID"
			}
		}
	}
	return "Bad Request: REPLY_MARKUP_BUY_EMPTY"
}

func (s *Server) answerPreCheckoutQuery(w http.ResponseWriter, method string, params url.Values) {
	ok := truthy(params.Get("ok"))
	if !ok && params.Get("error_message") == "" {
		s.writeError(w, method, params, 400, `Bad Request: parameter "error_message" is required`, 0)
		return
	}
	s.mu.Lock()
	// The query names no chat; the tap that minted it does. A query the stand
	// never issued, an empty id, one minted before a reset and one already
	// answered are refused the way Telegram refuses an answer to a query it
	// does not know.
	pending := s.preCheckouts[params.Get("pre_checkout_query_id")]
	if pending == nil {
		s.mu.Unlock()
		s.writeError(w, method, params, 400,
			"Bad Request: query is too old and response timeout expired or query ID is invalid", 0)
		return
	}
	delete(s.preCheckouts, params.Get("pre_checkout_query_id"))
	if ok {
		s.chargeLocked(pending)
	}
	s.mu.Unlock()
	s.writeResult(w, method, params, true)
}

func (s *Server) refundStarPayment(w http.ResponseWriter, method string, params url.Values) {
	userID, err := strconv.ParseInt(params.Get("user_id"), 10, 64)
	if err != nil || userID <= 0 {
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: invalid user_id specified", 0)
		return
	}
	id := params.Get("telegram_payment_charge_id")
	if id == "" {
		s.writeError(w, method, params, http.StatusBadRequest, `Bad Request: parameter "telegram_payment_charge_id" is required`, 0)
		return
	}

	s.mu.Lock()
	charge := s.starCharges[id]
	switch {
	case charge.payment == nil || charge.buyer.ID != userID:
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: CHARGE_ID_INVALID", 0)
		return
	case charge.refunded:
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: CHARGE_ALREADY_REFUNDED", 0)
		return
	}
	payment := charge.payment
	s.appendPaymentLocked(charge.chatID, s.botUser(), nil, &botapi.RefundedPayment{
		Currency:                payment.Currency,
		TotalAmount:             payment.TotalAmount,
		InvoicePayload:          payment.InvoicePayload,
		TelegramPaymentChargeID: payment.TelegramPaymentChargeID,
		ProviderPaymentChargeID: payment.ProviderPaymentChargeID,
	})
	s.mu.Unlock()
	s.writeResult(w, method, params, true)
}

// chargeLocked delivers the successful_payment service message Telegram sends
// once a pre-checkout is confirmed and the money is taken. Caller holds s.mu.
func (s *Server) chargeLocked(pending *preCheckout) {
	q := pending.query
	id := s.nextChargeIDLocked()
	payment := &botapi.SuccessfulPayment{
		Currency:                q.Currency,
		TotalAmount:             q.TotalAmount,
		InvoicePayload:          q.InvoicePayload,
		TelegramPaymentChargeID: id,
		ProviderPaymentChargeID: "provider-charge-" + strconv.Itoa(s.nextCharge),
	}
	if pending.subscriptionPeriod != 0 {
		payment.IsRecurring = true
		payment.IsFirstRecurring = true
		payment.SubscriptionExpirationDate = s.now().Unix() + pending.subscriptionPeriod
		s.subscriptions[id] = starSubscription{expires: payment.SubscriptionExpirationDate}
	}
	s.appendPaymentLocked(pending.chat, &q.From, payment, nil)
}

// nextChargeIDLocked skips IDs supplied by injected Stars payments or refunds.
func (s *Server) nextChargeIDLocked() string {
	for {
		s.nextCharge++
		id := "charge-" + strconv.Itoa(s.nextCharge)
		if _, taken := s.starCharges[id]; !taken {
			return id
		}
	}
}

// appendPaymentLocked stores a payment service message and queues it as the
// message update Telegram sends for it. Caller holds s.mu.
func (s *Server) appendPaymentLocked(chatID int64, from *botapi.User, payment *botapi.SuccessfulPayment, refund *botapi.RefundedPayment) (int, int) {
	date := s.now().Unix()
	if payment != nil && payment.Currency == xtrCurrency {
		id := payment.TelegramPaymentChargeID
		charge := s.starCharges[id]
		if charge.payment == nil {
			charge.chatID = chatID
			charge.buyer = *from
			charge.payment = payment
			s.starCharges[id] = charge
			s.recordStarTransactionLocked(charge, date, false)
			if charge.refunded {
				s.recordStarTransactionLocked(charge, date, true)
			}
		}
	}
	if refund != nil && refund.Currency == xtrCurrency {
		id := refund.TelegramPaymentChargeID
		charge := s.starCharges[id]
		if !charge.refunded {
			charge.refunded = true
			s.starCharges[id] = charge
			if charge.payment != nil {
				s.recordStarTransactionLocked(charge, date, true)
			}
		}
	}
	chat := s.ensureChatLocked(chatID, "", "", nil)
	msg := &botapi.Message{
		From:              from,
		Chat:              chat.wire(),
		Date:              date,
		SuccessfulPayment: payment,
		RefundedPayment:   refund,
	}
	stored := chat.appendLocked(msg, from.IsBot, "", false)
	return s.pushUpdateLocked(botapi.Update{Message: stored.clone()}), stored.msg.MessageID
}

// InvoicePay is the person's tap on the Pay button of an invoice.
type InvoicePay struct {
	ChatID    int64  `json:"chat_id,omitempty"`
	UserID    int64  `json:"user_id,omitempty"`
	Username  string `json:"username,omitempty"`
	FirstName string `json:"first_name,omitempty"`
	// MessageID names the invoice to pay; the newest one carrying an invoice
	// is the one when it is left out.
	MessageID int `json:"message_id,omitempty"`
	// InvoiceLink is a link from createInvoiceLink. It takes the place of MessageID.
	InvoiceLink string `json:"invoice_link,omitempty"`
}

// PayInvoice mints the pre_checkout_query Telegram sends when the person
// starts paying. The query carries the currency, the total and the payload of
// the invoice itself, so a bot that re-checks the price against its own
// catalogue meets whatever the invoice said - including a price that has
// moved on since.
func (s *Server) PayInvoice(in InvoicePay) (updateID int, queryID string, err error) {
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
	var invoice linkedInvoice
	if in.InvoiceLink != "" {
		if in.MessageID != 0 || in.ChatID != in.UserID || in.UserID <= 0 {
			return 0, "", errors.New("invoice links are paid in the buyer's private chat without a message_id")
		}
		var found bool
		invoice, found = s.invoiceLinks[in.InvoiceLink]
		if !found {
			return 0, "", errors.New("invoice link not found")
		}
	} else {
		chat := s.chats[in.ChatID]
		if chat == nil {
			return 0, "", fmt.Errorf("chat %d has no messages", in.ChatID)
		}
		target, err := s.invoiceToPayLocked(chat, in.MessageID)
		if err != nil {
			return 0, "", err
		}
		invoice = linkedInvoice{currency: target.msg.Invoice.Currency, amount: target.msg.Invoice.TotalAmount, payload: target.invoicePayload}
	}
	s.nextPreCheckout++
	id := "pcq-" + strconv.Itoa(s.nextPreCheckout)
	from := botapi.User{ID: in.UserID, FirstName: in.FirstName, Username: in.Username}
	query := botapi.PreCheckoutQuery{
		ID:             id,
		From:           from,
		Currency:       invoice.currency,
		TotalAmount:    invoice.amount,
		InvoicePayload: invoice.payload,
	}
	s.preCheckouts[id] = &preCheckout{chat: in.ChatID, query: query, subscriptionPeriod: invoice.subscriptionPeriod}
	return s.pushUpdateLocked(botapi.Update{PreCheckoutQuery: &query}), id, nil
}

// invoiceToPayLocked finds the invoice a Pay press is for: the one MessageID
// names, else the newest message still carrying an invoice.
func (s *Server) invoiceToPayLocked(chat *chatState, messageID int) (*storedMessage, error) {
	if messageID != 0 {
		target := chat.byID[messageID]
		if target == nil || target.deleted || target.msg.Invoice == nil {
			return nil, fmt.Errorf("message %d not found in chat %d", messageID, chat.id)
		}
		return target, nil
	}
	for i := len(chat.messages) - 1; i >= 0; i-- {
		m := chat.messages[i]
		if !m.deleted && m.msg.Invoice != nil {
			return m, nil
		}
	}
	return nil, fmt.Errorf("chat %d has no message with an invoice", chat.id)
}

// IncomingPayment is a payment service message Telegram delivers on its own:
// a charge taken outside a pre-checkout this stand watched, or a charge
// returned. A zero total and currency take what the newest invoice said.
type IncomingPayment struct {
	ChatID    int64  `json:"chat_id,omitempty"`
	UserID    int64  `json:"user_id,omitempty"`
	Username  string `json:"username,omitempty"`
	FirstName string `json:"first_name,omitempty"`
	// Kind is "successful" (the default) or "refunded".
	Kind                    string `json:"kind,omitempty"`
	Currency                string `json:"currency,omitempty"`
	TotalAmount             int64  `json:"total_amount,omitempty"`
	InvoicePayload          string `json:"invoice_payload,omitempty"`
	TelegramPaymentChargeID string `json:"telegram_payment_charge_id,omitempty"`
	ProviderPaymentChargeID string `json:"provider_payment_charge_id,omitempty"`
}

// problem says why a payment cannot be delivered whatever the chat holds: a
// kind the stand does not know, or a refund with no charge to return. It
// returns "" for a payment the stand can deliver.
func (in IncomingPayment) problem() string {
	switch strings.ToLower(in.Kind) {
	case "", "successful":
		return ""
	case "refunded":
		if in.TelegramPaymentChargeID == "" {
			return "telegram_payment_charge_id is required for a refund"
		}
		return ""
	}
	return "kind is successful or refunded"
}

// InjectPayment delivers a payment service message and returns the update id
// and the message id.
func (s *Server) InjectPayment(in IncomingPayment) (updateID, messageID int, err error) {
	if problem := in.problem(); problem != "" {
		return 0, 0, errors.New(problem)
	}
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
		return 0, 0, fmt.Errorf("chat %d has no messages", in.ChatID)
	}
	invoice := s.newestInvoiceLocked(chat)
	if in.Currency == "" {
		in.Currency = xtrCurrency
		if invoice != nil {
			in.Currency = invoice.msg.Invoice.Currency
		}
	}
	if in.TotalAmount == 0 && invoice != nil {
		in.TotalAmount = invoice.msg.Invoice.TotalAmount
	}
	if in.InvoicePayload == "" && invoice != nil {
		in.InvoicePayload = invoice.invoicePayload
	}
	if strings.EqualFold(in.Kind, "refunded") {
		refund := &botapi.RefundedPayment{
			Currency:                in.Currency,
			TotalAmount:             in.TotalAmount,
			InvoicePayload:          in.InvoicePayload,
			TelegramPaymentChargeID: in.TelegramPaymentChargeID,
			ProviderPaymentChargeID: in.ProviderPaymentChargeID,
		}
		upd, id := s.appendPaymentLocked(in.ChatID, paymentUser(in), nil, refund)
		return upd, id, nil
	}
	charge := in.TelegramPaymentChargeID
	if charge == "" {
		charge = s.nextChargeIDLocked()
	} else {
		s.nextCharge++
	}
	provider := in.ProviderPaymentChargeID
	if provider == "" {
		provider = "provider-charge-" + strconv.Itoa(s.nextCharge)
	}
	payment := &botapi.SuccessfulPayment{
		Currency:                in.Currency,
		TotalAmount:             in.TotalAmount,
		InvoicePayload:          in.InvoicePayload,
		TelegramPaymentChargeID: charge,
		ProviderPaymentChargeID: provider,
	}
	upd, id := s.appendPaymentLocked(in.ChatID, paymentUser(in), payment, nil)
	return upd, id, nil
}

func paymentUser(in IncomingPayment) *botapi.User {
	return &botapi.User{ID: in.UserID, FirstName: in.FirstName, Username: in.Username}
}

func (s *Server) newestInvoiceLocked(chat *chatState) *storedMessage {
	for i := len(chat.messages) - 1; i >= 0; i-- {
		m := chat.messages[i]
		if !m.deleted && m.msg.Invoice != nil {
			return m
		}
	}
	return nil
}
