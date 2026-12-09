package server

import (
	"net/http"
	"net/url"
	"testing"
	"time"
)

func TestStarsTransactions_RecoverPaymentAndRefund(t *testing.T) {
	s := newStand(t, Options{})
	if err := starsInvoice(s, nil); err != nil {
		t.Fatal(err)
	}
	if _, body := s.call("getUpdates", url.Values{"allowed_updates": {`["pre_checkout_query"]`}}); body["ok"] != true {
		t.Fatalf("subscribe: %v", body)
	}
	_, query, err := s.fake.PayInvoice(InvoicePay{})
	if err != nil {
		t.Fatal(err)
	}
	if err := answerCheckout(s, query, "true", ""); err != nil {
		t.Fatal(err)
	}
	paid := successfulPayment(s)
	charge := paid.TelegramPaymentChargeID
	// Delivery can replay, but only one actual charge goes in the journal.
	if _, _, err := s.fake.InjectPayment(IncomingPayment{TelegramPaymentChargeID: charge}); err != nil {
		t.Fatal(err)
	}
	if code, body := s.call("getMyStarBalance", nil); code != http.StatusOK || body["result"].(map[string]any)["amount"] != float64(150) {
		t.Fatalf("balance: %d %v", code, body)
	}
	if code, body := s.call("refundStarPayment", url.Values{"user_id": {"4242"}, "telegram_payment_charge_id": {charge}}); code != http.StatusOK {
		t.Fatalf("refund: %d %v", code, body)
	}
	if _, _, err := s.fake.InjectPayment(IncomingPayment{Kind: "refunded", TelegramPaymentChargeID: charge}); err != nil {
		t.Fatal(err)
	}
	_, batch := s.call("getUpdates", nil)
	if got := updates(t, batch); len(got) != 1 || got[0]["pre_checkout_query"] == nil {
		t.Fatalf("payment update was not suppressed: %v", got)
	}
	for _, tc := range []struct {
		offset, side string
	}{
		{"0", "receiver"}, {"1", "source"},
	} {
		code, body := s.call("getStarTransactions", url.Values{"limit": {"1"}, "offset": {tc.offset}})
		if code != http.StatusOK {
			t.Fatalf("history: %d %v", code, body)
		}
		entries := body["result"].(map[string]any)["transactions"].([]any)
		if len(entries) != 1 {
			t.Fatalf("history page: %v", entries)
		}
		entry := entries[0].(map[string]any)
		partner, _ := entry[tc.side].(map[string]any)
		if entry["id"] != charge || entry["amount"] != float64(150) || partner["type"] != "user" ||
			partner["invoice_payload"] != "order-7" || partner["user"].(map[string]any)["id"] != float64(4242) {
			t.Fatalf("expected %s transaction for %s: %v", tc.side, charge, entry)
		}
	}
	for _, afterReset := range []bool{false, true} {
		if afterReset {
			s.fake.Reset()
		}
		if code, body := s.call("getMyStarBalance", nil); code != http.StatusOK || body["result"].(map[string]any)["amount"] != float64(0) {
			t.Fatalf("empty balance: %d %v", code, body)
		}
	}
}

func TestStarsSubscription_CancelResumeAndRenew(t *testing.T) {
	s := newStand(t, Options{Now: func() time.Time { return time.Unix(1700000000, 0) }})
	form := starsInvoiceForm()
	form.Set("subscription_period", "2592000")
	status, body := s.call("createInvoiceLink", form)
	if status != http.StatusOK {
		t.Fatalf("createInvoiceLink: %d %v", status, body)
	}
	link := body["result"].(string)
	status, body = s.sim("POST", "/sim/invoice/pay", map[string]any{"invoice_link": link})
	if status != http.StatusOK {
		t.Fatalf("pay: %d %v", status, body)
	}
	if err := answerCheckout(s, body["pre_checkout_query_id"].(string), "true", ""); err != nil {
		t.Fatal(err)
	}
	first := successfulPayment(s)
	if first == nil || !first.IsRecurring || !first.IsFirstRecurring || first.SubscriptionExpirationDate == 0 {
		t.Fatalf("initial subscription: %v", first)
	}
	charge := first.TelegramPaymentChargeID
	renew := func(wantStatus int) {
		t.Helper()
		code, body := s.sim("POST", "/sim/invoice/renew", map[string]any{"telegram_payment_charge_id": charge})
		if code != wantStatus {
			t.Fatalf("renew: %d %v, want %d", code, body, wantStatus)
		}
	}
	renew(http.StatusConflict)
	setCanceled := func(user, canceled string, want int) {
		t.Helper()
		code, body := s.call("editUserStarSubscription", url.Values{
			"user_id": {user}, "telegram_payment_charge_id": {charge}, "is_canceled": {canceled},
		})
		if code != want {
			t.Fatalf("editUserStarSubscription: %d %v, want %d", code, body, want)
		}
	}
	setCanceled("4243", "true", http.StatusBadRequest)
	setCanceled("4242", "true", http.StatusOK)
	if code, body := s.sim("POST", "/sim/clock/advance", map[string]any{"seconds": 2592000}); code != http.StatusOK {
		t.Fatalf("advance: %d %v", code, body)
	}
	renew(http.StatusConflict)
	setCanceled("4242", "false", http.StatusOK)
	renew(http.StatusOK)
	renew(http.StatusConflict)
	msgs := s.fake.Chat(4242).Messages
	next := msgs[len(msgs)-1].SuccessfulPayment
	if next == nil || !next.IsRecurring || next.IsFirstRecurring || next.TelegramPaymentChargeID == charge ||
		next.SubscriptionExpirationDate != first.SubscriptionExpirationDate+2592000 {
		t.Fatalf("renewed subscription: %v", next)
	}
}

func TestCreateInvoiceLink_RefusesInvalidSubscription(t *testing.T) {
	s := newStand(t, Options{})
	form := starsInvoiceForm()
	form.Set("subscription_period", "60")
	status, body := s.call("createInvoiceLink", form)
	if status != http.StatusBadRequest || body["description"] != "Bad Request: STARS_INVOICE_INVALID" {
		t.Fatalf("createInvoiceLink: %d %v", status, body)
	}

	form.Set("subscription_period", "2592000")
	status, body = s.call("createInvoiceLink", form)
	if status != http.StatusOK {
		t.Fatalf("createInvoiceLink: %d %v", status, body)
	}
	link := body["result"].(string)
	s.fake.Reset()
	if status, body := s.sim("POST", "/sim/invoice/pay", map[string]any{"invoice_link": link}); status != http.StatusNotFound {
		t.Fatalf("pay retired invoice link: %d %v", status, body)
	}
}
