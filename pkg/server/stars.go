package server

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/EvilFreelancer/tgfake/pkg/botapi"
)

const starsSubscriptionPeriod = 30 * 24 * 60 * 60

type linkedInvoice struct {
	currency           string
	amount             int64
	payload            string
	subscriptionPeriod int64
}

func (s *Server) createInvoiceLink(w http.ResponseWriter, method string, params url.Values) {
	invoice, problem := readInvoice(params)
	period := integerOf(params.Get("subscription_period"))
	if problem == "" && period > 0 && (invoice.Currency != xtrCurrency || period != starsSubscriptionPeriod || invoice.TotalAmount > 10000) {
		problem = "Bad Request: STARS_INVOICE_INVALID"
	}
	if problem != "" {
		s.writeError(w, method, params, http.StatusBadRequest, problem, 0)
		return
	}
	s.mu.Lock()
	s.nextInvoiceLink++
	link := "https://t.me/$tgfake-" + strconv.Itoa(s.nextInvoiceLink)
	s.invoiceLinks[link] = linkedInvoice{
		currency: invoice.Currency, amount: invoice.TotalAmount,
		payload: params.Get("payload"), subscriptionPeriod: max(period, 0),
	}
	s.mu.Unlock()
	s.writeResult(w, method, params, link)
}

type starTransactionPartner struct {
	Type               string      `json:"type"`
	TransactionType    string      `json:"transaction_type"`
	User               botapi.User `json:"user"`
	InvoicePayload     string      `json:"invoice_payload,omitempty"`
	SubscriptionPeriod int64       `json:"subscription_period,omitempty"`
}

type starTransaction struct {
	ID       string                  `json:"id"`
	Amount   int64                   `json:"amount"`
	Date     int64                   `json:"date"`
	Source   *starTransactionPartner `json:"source,omitempty"`
	Receiver *starTransactionPartner `json:"receiver,omitempty"`
}

// recordStarTransactionLocked records the charge or its refund exactly once
// when called for the corresponding state transition.
func (s *Server) recordStarTransactionLocked(charge starCharge, date int64, refund bool) {
	payment := charge.payment
	partner := &starTransactionPartner{
		Type: "user", TransactionType: "invoice_payment", User: charge.buyer,
		InvoicePayload: payment.InvoicePayload,
	}
	if payment.IsRecurring {
		partner.SubscriptionPeriod = starsSubscriptionPeriod
	}
	tx := starTransaction{ID: payment.TelegramPaymentChargeID, Amount: payment.TotalAmount, Date: date}
	if refund {
		tx.Receiver = partner
		s.starBalance -= tx.Amount
	} else {
		tx.Source = partner
		s.starBalance += tx.Amount
	}
	s.starHistory = append(s.starHistory, tx)
}

func (s *Server) getStarTransactions(w http.ResponseWriter, method string, params url.Values) {
	offset := max(0, atoi(params.Get("offset")))
	limit := 100
	if parsed, err := strconv.Atoi(params.Get("limit")); err == nil {
		limit = min(100, max(1, parsed))
	}
	s.mu.Lock()
	end := len(s.starHistory) - min(offset, len(s.starHistory))
	count := min(end, limit)
	page := make([]starTransaction, count)
	for i := range page {
		page[i] = s.starHistory[end-1-i]
	}
	s.mu.Unlock()
	s.writeResult(w, method, params, map[string]any{"transactions": page})
}

func (s *Server) getMyStarBalance(w http.ResponseWriter, method string, params url.Values) {
	s.mu.Lock()
	balance := s.starBalance
	s.mu.Unlock()
	s.writeResult(w, method, params, map[string]int64{"amount": balance})
}

type starSubscription struct {
	expires  int64
	canceled bool
}

func (s *Server) editUserStarSubscription(w http.ResponseWriter, method string, params url.Values) {
	userID := integerOf(params.Get("user_id"))
	if userID <= 0 {
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: invalid user_id specified", 0)
		return
	}
	id := params.Get("telegram_payment_charge_id")
	s.mu.Lock()
	sub, found := s.subscriptions[id]
	charge := s.starCharges[id]
	if !found || charge.buyer.ID != userID || charge.refunded {
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: CHARGE_ID_INVALID", 0)
		return
	}
	sub.canceled = truthy(params.Get("is_canceled"))
	s.subscriptions[id] = sub
	s.mu.Unlock()
	s.writeResult(w, method, params, true)
}

// simInvoiceRenew simulates a charge at the end of the paid period. Telegram
// renews a subscription without another pre-checkout query.
func (s *Server) simInvoiceRenew(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ChargeID string `json:"telegram_payment_charge_id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.ChargeID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "telegram_payment_charge_id is required"})
		return
	}

	s.mu.Lock()
	sub, found := s.subscriptions[in.ChargeID]
	charge := s.starCharges[in.ChargeID]
	if !found {
		s.mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "subscription not found"})
		return
	}
	now := s.now().Unix()
	if sub.canceled || charge.refunded || now < sub.expires {
		s.mu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]any{"error": "subscription cannot renew now"})
		return
	}
	sub.expires = now + starsSubscriptionPeriod
	s.subscriptions[in.ChargeID] = sub
	payment := *charge.payment
	payment.IsFirstRecurring = false
	payment.SubscriptionExpirationDate = sub.expires
	payment.TelegramPaymentChargeID = s.nextChargeIDLocked()
	payment.ProviderPaymentChargeID = "provider-charge-" + strconv.Itoa(s.nextCharge)
	updateID, messageID := s.appendPaymentLocked(charge.chatID, &charge.buyer, &payment, nil)
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"update_id": updateID, "message_id": messageID})
}
