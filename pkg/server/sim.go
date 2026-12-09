package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/EvilFreelancer/tgfake/pkg/webapp"
)

// The simulation API is the other side of the fake: where the person in the
// chat would be. It injects what a user does and reads back what the bot did.
//
//	POST /sim/message           {chat_id, chat_type, user_id, username, text, reply_to_message_id, mention}
//	POST /sim/keyboard/press    {chat_id, user_id, username, first_name, row, column}
//	POST /sim/callback          {chat_id, user_id, message_id, data} or {chat_id, label}
//	POST /sim/widget/query      {chat_id, user_id, message_id, data}
//	GET  /sim/widget/answer?id=  whether the bot answered, and its data
//	POST /sim/draft/stop        {chat_id, draft_id}
//	POST /sim/invoice/pay       {chat_id, message_id, user_id, username, first_name}
//	POST /sim/payment           {chat_id, user_id, kind, currency, total_amount, invoice_payload, ...}
//	GET  /sim/outbox?method=&since=
//	GET  /sim/outbox/count?method=
//	GET  /sim/chat/{id}?format=text
//	GET  /sim/file/{id}
//	GET  /sim/chats
//	GET  /sim/state
//	GET  /sim/clock
//	POST /sim/clock/advance     {seconds}
//	POST /sim/clock/set         {unix}
//	POST /sim/webapp/launch     {chat_id, user_id, username, first_name, url, start_param, color_scheme, platform, version}
//	GET  /sim/webapp/theme/{light|dark}
//	POST /sim/fault             {method, code, description, retry_after, times, contains, chat_id, target, path, delay_ms, disconnect, after_apply} or {method | target, clear: true}
//	DELETE /sim/fault
//	POST /sim/reset
func (s *Server) registerSim(mux *http.ServeMux) {
	mux.HandleFunc("POST /sim/keyboard/press", s.simKeyboardPress)
	mux.HandleFunc("POST /sim/message", s.simMessage)
	mux.HandleFunc("POST /sim/callback", s.simCallback)
	mux.HandleFunc("POST /sim/widget/query", s.simWidgetQuery)
	mux.HandleFunc("GET /sim/widget/answer", s.simWidgetAnswer)
	mux.HandleFunc("POST /sim/draft/stop", s.simDraftStop)
	mux.HandleFunc("POST /sim/invoice/pay", s.simInvoicePay)
	mux.HandleFunc("POST /sim/payment", s.simPayment)
	mux.HandleFunc("GET /sim/outbox", s.simOutbox)
	mux.HandleFunc("GET /sim/outbox/count", s.simOutboxCount)
	mux.HandleFunc("GET /sim/chat/{id}", s.simChat)
	mux.HandleFunc("GET /sim/file/{id}", s.simFile)
	mux.HandleFunc("GET /sim/chats", s.simChats)
	mux.HandleFunc("GET /sim/state", s.simState)
	mux.HandleFunc("GET /sim/clock", s.simClock)
	mux.HandleFunc("POST /sim/clock/advance", s.simClockAdvance)
	mux.HandleFunc("POST /sim/clock/set", s.simClockSet)
	mux.HandleFunc("POST /sim/webapp/launch", s.simWebAppLaunch)
	mux.HandleFunc("GET /sim/webapp/theme/{scheme}", s.simWebAppTheme)
	mux.HandleFunc("POST /sim/fault", s.simFault)
	mux.HandleFunc("DELETE /sim/fault", s.simClearFaults)
	mux.HandleFunc("POST /sim/reset", s.simReset)
	mux.HandleFunc("POST /sim/chat/configure", s.simConfigureChat)
	mux.HandleFunc("POST /sim/inline", s.simInline)
	mux.HandleFunc("GET /sim/inline", s.simInlineResults)
	mux.HandleFunc("POST /sim/inline/choose", s.simChooseInline)
	mux.HandleFunc("POST /sim/webapp/data", s.simWebAppData)
	mux.HandleFunc("POST /sim/webapp/share", s.simSharePrepared)
	mux.HandleFunc("POST /sim/media", s.simMedia)
	mux.HandleFunc("POST /sim/user/profile", s.simUserProfile)
	mux.HandleFunc("POST /sim/member", s.simMemberLifecycle)
	mux.HandleFunc("POST /sim/join-request", s.simJoinRequest)
	mux.HandleFunc("POST /sim/message/edit", s.simEditIncomingMessage)
	mux.HandleFunc("POST /sim/reaction", s.simMessageReaction)
	mux.HandleFunc("POST /sim/poll/vote", s.simPollVote)
	mux.HandleFunc("POST /sim/chat/migrate", s.simMigrateChat)
}

func (s *Server) simClock(w http.ResponseWriter, _ *http.Request) {
	writeClock(w, s.now())
}

func (s *Server) simClockAdvance(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Seconds int64 `json:"seconds"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	s.clockMu.Lock()
	s.clockOffset += time.Duration(in.Seconds) * time.Second
	base := s.clockBase()
	now := base.Add(s.clockOffset)
	s.clockMu.Unlock()
	s.refreshPollTimers()
	writeClock(w, now)
}

func (s *Server) simClockSet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Unix int64 `json:"unix"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	s.clockMu.Lock()
	base := s.clockBase()
	s.clockOffset = time.Unix(in.Unix, 0).Sub(base)
	now := base.Add(s.clockOffset)
	s.clockMu.Unlock()
	s.refreshPollTimers()
	writeClock(w, now)
}

func writeClock(w http.ResponseWriter, now time.Time) {
	writeJSON(w, http.StatusOK, map[string]any{"unix": now.Unix(), "time": now.Format(time.RFC3339Nano)})
}

func (s *Server) simMessage(w http.ResponseWriter, r *http.Request) {
	var raw incomingMessageJSON
	if !readJSON(w, r, &raw) {
		return
	}
	in, valueSupplied, valueNull := raw.message()
	if problem := diceProblem(in, valueSupplied, valueNull); problem != "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": problem})
		return
	}
	if strings.TrimSpace(in.Text) == "" && in.Sticker == nil && in.Dice == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "text is empty"})
		return
	}
	if problem := s.incomingMessageProblem(in); problem != "" {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": problem})
		return
	}
	// The value is drawn here, so the answer can name the one the bot reads.
	in.Dice = thrownDice(in.Dice)
	upd, msgID := s.InjectMessage(in)
	answer := map[string]any{"update_id": upd, "message_id": msgID}
	if in.Dice != nil {
		answer["dice"] = in.Dice
	}
	writeJSON(w, http.StatusOK, answer)
}

func (s *Server) simCallback(w http.ResponseWriter, r *http.Request) {
	var in IncomingCallback
	if !readJSON(w, r, &in) {
		return
	}
	if in.Data == "" && in.Label == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "data or label is required"})
		return
	}
	upd, id, err := s.InjectCallback(in)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"update_id": upd, "callback_query_id": id})
}

func (s *Server) simDraftStop(w http.ResponseWriter, r *http.Request) {
	var in DraftStop
	if !readJSON(w, r, &in) {
		return
	}
	upd, err := s.StopDraft(in)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"update_id": upd})
}

// simInvoicePay is the person's tap on the Pay button of an invoice. It
// queues the pre_checkout_query Telegram sends before it takes any money; the
// charge itself follows only if the bot confirms with answerPreCheckoutQuery.
func (s *Server) simInvoicePay(w http.ResponseWriter, r *http.Request) {
	var in InvoicePay
	if !readJSON(w, r, &in) {
		return
	}
	upd, id, err := s.PayInvoice(in)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"update_id": upd, "pre_checkout_query_id": id})
}

// simPayment delivers a payment service message of its own: a charge taken
// outside a pre-checkout this stand watched, or a charge returned.
func (s *Server) simPayment(w http.ResponseWriter, r *http.Request) {
	var in IncomingPayment
	if !readJSON(w, r, &in) {
		return
	}
	if problem := in.problem(); problem != "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": problem})
		return
	}
	upd, id, err := s.InjectPayment(in)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"update_id": upd, "message_id": id})
}

func (s *Server) simOutbox(w http.ResponseWriter, r *http.Request) {
	since := atoi(r.URL.Query().Get("since"))
	calls := s.Calls(r.URL.Query().Get("method"))
	out := make([]Call, 0, len(calls))
	for _, c := range calls {
		if c.Seq > since {
			out = append(out, c)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"calls": out})
}

func (s *Server) simOutboxCount(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"count": len(s.Calls(r.URL.Query().Get("method")))})
}

func (s *Server) simChat(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "chat id must be an integer"})
		return
	}
	view := s.Chat(id)
	if r.URL.Query().Get("format") == "text" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(view.Text()))
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// simFile serves the bytes the bot uploaded under a file_id, so the page can
// show a photo or download a document.
func (s *Server) simFile(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	f := s.files[r.PathValue("id")]
	s.mu.Unlock()
	if f == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "no such file"})
		return
	}
	w.Header().Set("Content-Type", f.mimeType)
	_, _ = w.Write(f.data)
}

func (s *Server) simChats(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"chats": s.Chats()})
}

func (s *Server) simState(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	pending := len(s.pending)
	next := s.nextUpdate
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"bot":             s.me(),
		"pending_updates": pending,
		"next_update_id":  next,
		"allowed_updates": s.AllowedUpdates(),
		"commands":        s.Commands(),
		"command_lists":   s.CommandLists(),
		"menu_button":     s.MenuButton(0),
		"faults":          s.Faults(),
		"calls":           len(s.Calls("")),
	})
}

// simWebAppLaunch opens a Mini App the way the person would: from a web_app
// button (url) or from the chat's menu button (no url). The answer is the
// address the client loads and the signed launch data in it.
func (s *Server) simWebAppLaunch(w http.ResponseWriter, r *http.Request) {
	var in WebAppLaunch
	if !readJSON(w, r, &in) {
		return
	}
	launched, err := s.LaunchWebApp(in)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, launched)
}

// simWebAppTheme serves the theme parameters of a Telegram theme, what the
// page sends an open Mini App in theme_changed when the person switches it.
func (s *Server) simWebAppTheme(w http.ResponseWriter, r *http.Request) {
	scheme := r.PathValue("scheme")
	if scheme != "light" && scheme != "dark" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "scheme is light or dark"})
		return
	}
	writeJSON(w, http.StatusOK, webapp.ThemeParams(scheme))
}

func (s *Server) simFault(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Fault
		Clear bool `json:"clear"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	// A rule that could never fire would quietly become another one.
	switch {
	case in.Target != "" && in.Target != "file":
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "target is empty for Bot API methods or file for downloads"})
		return
	case in.Target == "file" && in.ChatID != 0:
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "a download names no chat, so chat_id cannot match it"})
		return
	case in.Target == "" && in.Path != "":
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "path matches downloads only, with target file"})
		return
	}
	if in.Clear {
		method := in.Method
		if in.Target == "file" {
			method = "file:*"
		}
		s.ClearFault(method)
	} else {
		s.SetFault(in.Fault)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "faults": s.Faults()})
}

func (s *Server) simClearFaults(w http.ResponseWriter, _ *http.Request) {
	s.ClearFaults()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) simReset(w http.ResponseWriter, _ *http.Request) {
	s.Reset()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func readJSON(w http.ResponseWriter, r *http.Request, into any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.UseNumber()
	if err := dec.Decode(into); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON body: " + err.Error()})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
