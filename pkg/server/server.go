// Package server is the tgfake server, a stand-in for the Telegram Bot API: an HTTP server that
// answers the methods a bot calls, keeps the chats it is sent, and hands out
// the updates an operator or a test injects. It speaks the wire format only -
// urlencoded forms, JSON or multipart in, {"ok":true,"result":...} out - so
// any Bot API client can be pointed at it by replacing the
// https://api.telegram.org origin with the server's. cmd/tgfake serves it on a
// port with a chat page; a Go test runs it in-process on httptest.
//
// The fake is deliberately literal about the parts a bot can get wrong: update
// ids grow across a Reset, getUpdates honours offset and long-polls, a
// command needs its bot_command entity, an edit that changes nothing is
// refused the way api.telegram.org refuses it, and a fault can be scheduled
// for any method.
package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/EvilFreelancer/tgfake/internal/chatpage"
	"github.com/EvilFreelancer/tgfake/pkg/botapi"
)

// Options configures a Server.
type Options struct {
	// Token, when set, is the only token accepted in /bot<token>/ paths; empty
	// accepts any.
	Token string
	// BotUsername is what getMe reports; a bot matches @mentions on it.
	BotUsername string
	// BotFirstName is the bot's name: what getMe reports and what the bot's
	// own messages carry in from.first_name.
	BotFirstName string
	// BotID is the user id getMe reports.
	BotID int64
	// MaxPollWait caps how long getUpdates holds a request open, whatever
	// timeout the client asked for. Tests keep it short so a server closes
	// promptly; the command defaults to Telegram's 30 s.
	MaxPollWait time.Duration
	// AllowedUpdates is the subscription the bot starts with, as Telegram
	// remembers the last allowed_updates a bot asked for: nil delivers every
	// kind. A previous bot process may have left "message" alone behind, and
	// a poll that names no allowed_updates inherits that.
	AllowedUpdates []string
	// Logf, when set, receives one line per Bot API call.
	Logf func(format string, args ...any)
	// HTTPClient is used for media URL downloads and webhook delivery. Nil
	// uses a client with a ten-second timeout.
	HTTPClient *http.Client
	// InlineMode is the BotFather inline-mode setting getMe reports.
	InlineMode bool
	// AllowHTTPWebhook permits non-loopback HTTP webhook URLs on any port
	// for container test networks. False preserves Telegram's URL checks.
	AllowHTTPWebhook bool
	// Now supplies the server clock. Nil uses time.Now. Tests may provide a
	// deterministic clock and advance it through the simulation API.
	Now func() time.Time
}

// The bot a Server with no options plays.
const (
	DefaultBotUsername  = "tgfake_bot"
	DefaultBotFirstName = "tgfake"
	DefaultBotID        = int64(7000000001)
)

const (
	defaultMaxPollWait = 30 * time.Second
	defaultPollLimit   = 100
)

// Call is one Bot API request the fake answered, kept in the outbox.
type Call struct {
	Fault        *Fault            `json:"fault,omitempty"`
	Applied      bool              `json:"applied"`
	ResponseSent bool              `json:"response_sent"`
	Seq          int               `json:"seq"`
	At           time.Time         `json:"at"`
	Method       string            `json:"method"`
	Params       map[string]string `json:"params"`
	Status       int               `json:"status"`
	Response     json.RawMessage   `json:"response"`
}

// storedFile is incoming or outgoing media retained by the stand.
type storedFile struct {
	id        string
	name      string
	mimeType  string
	data      []byte
	width     int
	height    int
	kind      string
	duration  int
	length    int
	performer string
	title     string
}

// Server is the fake Bot API. Every method is safe for concurrent use.
type Server struct {
	opts Options

	mu           sync.Mutex
	nextUpdate   int
	pending      []botapi.Update
	allowed      []string // update kinds delivered; nil = every kind
	wake         chan struct{}
	closing      chan struct{}
	closeOnce    sync.Once
	chats        map[int64]*chatState
	calls        []Call
	faults       map[string]*Fault
	commandLists map[commandKey][]botapi.BotCommand
	nextCbq      int
	cbqChat      map[string]int64 // callback query id → chat the tap came from
	// preCheckouts holds the pre_checkout_query calls issued and not yet
	// answered. A query takes exactly one answer, as a callback query does.
	preCheckouts    map[string]*preCheckout
	nextPreCheckout int
	invoiceLinks    map[string]linkedInvoice
	nextInvoiceLink int
	starCharges     map[string]starCharge
	starHistory     []starTransaction
	starBalance     int64
	subscriptions   map[string]starSubscription
	nextCharge      int // numbers the charge ids of payment service messages
	files           map[string]*storedFile
	nextFileID      int
	now             func() time.Time
	clockMu         sync.Mutex
	clockBase       func() time.Time
	clockOffset     time.Duration

	// token is the one in the path of the latest Bot API call: what launch
	// data is signed with when Options.Token is not set.
	token           string
	defaultMenu     *botapi.MenuButton           // the bot's menu button; nil shows its commands
	chatMenus       map[int64]*botapi.MenuButton // private chats' own menu buttons
	nextQuery       int                          // numbers the query_id of Mini App launches
	webQueries      map[string]webQuery
	inlineQueries   map[string]*inlineQueryState
	inlineMessages  map[string]*storedMessage
	prepared        map[string]preparedMessage
	profiles        map[int64]botapi.UserProfilePhotos
	joinRequests    map[int64]map[int64]*botapi.ChatJoinRequest
	migrations      map[int64]int64
	nextInline      int
	nextAlbum       int
	sharedWidgets   map[string]*sharedWidget
	widgetQueries   map[string]*widgetAnswer
	nextWidget      int
	nextWidgetQuery int
	webhook         webhookState
	webhookDone     chan struct{}
	networkCtx      context.Context
	stopNetwork     context.CancelFunc
}

// New returns a Server with nothing in it.
func New(opts Options) *Server {
	if opts.BotUsername == "" {
		opts.BotUsername = DefaultBotUsername
	}
	if opts.BotFirstName == "" {
		opts.BotFirstName = DefaultBotFirstName
	}
	if opts.BotID == 0 {
		opts.BotID = DefaultBotID
	}
	if opts.MaxPollWait <= 0 {
		opts.MaxPollWait = defaultMaxPollWait
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{Timeout: 10 * time.Second}
	}
	clockBase := opts.Now
	if clockBase == nil {
		clockBase = time.Now
	}
	s := &Server{
		opts:           opts,
		nextUpdate:     1,
		allowed:        append([]string(nil), opts.AllowedUpdates...),
		wake:           make(chan struct{}),
		closing:        make(chan struct{}),
		chats:          map[int64]*chatState{},
		faults:         map[string]*Fault{},
		cbqChat:        map[string]int64{},
		preCheckouts:   map[string]*preCheckout{},
		invoiceLinks:   map[string]linkedInvoice{},
		starCharges:    map[string]starCharge{},
		subscriptions:  map[string]starSubscription{},
		files:          map[string]*storedFile{},
		clockBase:      clockBase,
		chatMenus:      map[int64]*botapi.MenuButton{},
		webQueries:     map[string]webQuery{},
		inlineQueries:  map[string]*inlineQueryState{},
		inlineMessages: map[string]*storedMessage{},
		prepared:       map[string]preparedMessage{},
		webhookDone:    make(chan struct{}),
		profiles:       map[int64]botapi.UserProfilePhotos{},
		sharedWidgets:  map[string]*sharedWidget{},
		widgetQueries:  map[string]*widgetAnswer{},
		joinRequests:   map[int64]map[int64]*botapi.ChatJoinRequest{},
		migrations:     map[int64]int64{},
	}
	s.now = func() time.Time {
		s.clockMu.Lock()
		defer s.clockMu.Unlock()
		return s.clockBase().Add(s.clockOffset)
	}
	s.networkCtx, s.stopNetwork = context.WithCancel(context.Background())
	go s.deliverWebhooks()
	return s
}

// Handler serves the Bot API under /bot<token>/<method>, the simulation API
// under /sim/ and the chat page at /.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.registerSim(mux)
	mux.HandleFunc("GET /file/", s.serveFile)
	mux.HandleFunc("/{$}", chatpage.Serve)
	mux.HandleFunc("/", s.serveBotAPI)
	return mux
}

// Close releases every getUpdates request held open, so an http server in
// front of the fake can shut down without waiting for a poll to time out.
// Call it before httptest.Server.Close.
func (s *Server) Close() {
	s.closeOnce.Do(func() {
		close(s.closing)
		s.stopNetwork()
		s.mu.Lock()
		if s.webhook.cancel != nil {
			s.webhook.cancel()
		}
		s.mu.Unlock()
		<-s.webhookDone
	})
}

// Reset forgets the chats, the outbox, the faults, the commands, the menu
// buttons and the uploaded files. Update ids keep growing: a bot that is polling remembers
// the last id it confirmed and would drop anything numbered below it. The
// allowed_updates subscription stays as well, on purpose: Telegram keeps it
// with the token, not with the chats, so a reset between two runs of a bot
// leaves it what the previous run asked for - SetAllowedUpdates puts it back
// to anything else.
func (s *Server) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = nil
	s.chats = map[int64]*chatState{}
	s.calls = nil
	s.faults = map[string]*Fault{}
	s.commandLists = map[commandKey][]botapi.BotCommand{}
	s.nextCbq = 0
	s.cbqChat = map[string]int64{}
	// Keep pre-checkout and charge ids advancing so a request issued before
	// reset cannot change a query or charge created after it.
	s.preCheckouts = map[string]*preCheckout{}
	s.invoiceLinks = map[string]linkedInvoice{}
	s.starCharges = map[string]starCharge{}
	s.starHistory = nil
	s.starBalance = 0
	s.subscriptions = map[string]starSubscription{}
	s.files = map[string]*storedFile{}
	s.nextFileID = 0
	s.defaultMenu = nil
	s.chatMenus = map[int64]*botapi.MenuButton{}
	s.webQueries = map[string]webQuery{}
	s.inlineQueries = map[string]*inlineQueryState{}
	s.inlineMessages = map[string]*storedMessage{}
	s.prepared = map[string]preparedMessage{}
	s.profiles = map[int64]botapi.UserProfilePhotos{}
	s.sharedWidgets = map[string]*sharedWidget{}
	s.widgetQueries = map[string]*widgetAnswer{}
	s.joinRequests = map[int64]map[int64]*botapi.ChatJoinRequest{}
	s.migrations = map[int64]int64{}
	s.wakeLocked()
}

// BotUsername is the name getMe reports.
func (s *Server) BotUsername() string { return s.opts.BotUsername }

// SetAllowedUpdates sets the subscription as a previous bot process would
// have left it; nil means every kind. A poll naming allowed_updates replaces
// it, a poll naming none keeps it.
func (s *Server) SetAllowedUpdates(kinds []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.allowed = append([]string(nil), kinds...)
	if len(s.allowed) == 0 {
		s.allowed = nil
	}
}

// AllowedUpdates is the subscription in force; nil means every kind.
func (s *Server) AllowedUpdates() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.allowed...)
}

// File returns a copy of the bytes the bot uploaded under a file_id.
func (s *Server) File(id string) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.files[id]
	if f == nil {
		return nil, false
	}
	return append([]byte(nil), f.data...), true
}

// Calls returns the outbox, oldest first; method filters by Bot API method
// name (case-insensitive) and "" returns everything.
func (s *Server) Calls(method string) []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Call, 0, len(s.calls))
	for _, c := range s.calls {
		if method == "" || strings.EqualFold(c.Method, method) {
			c.Fault = copyPointer(c.Fault)
			c.Response = append(json.RawMessage(nil), c.Response...)
			params := make(map[string]string, len(c.Params))
			for k, v := range c.Params {
				params[k] = v
			}
			c.Params = params
			out = append(out, c)
		}
	}
	return out
}

// WaitCall blocks until the outbox holds at least n calls of method, or
// timeout passes; it reports which.
func (s *Server) WaitCall(method string, n int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if len(s.Calls(method)) >= n {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// record appends a call to the outbox. Caller holds s.mu.
func (s *Server) recordLocked(method string, params url.Values, status int, body []byte) {
	flat := make(map[string]string, len(params))
	for k := range params {
		flat[k] = params.Get(k)
	}
	s.calls = append(s.calls, Call{
		Applied:      status >= 200 && status < 300,
		ResponseSent: true,
		Seq:          len(s.calls) + 1,
		At:           s.now(),
		Method:       method,
		Params:       flat,
		Status:       status,
		Response:     json.RawMessage(append([]byte(nil), body...)),
	})
	if s.opts.Logf != nil {
		s.opts.Logf("%s %d %s", method, status, summarizeParams(flat))
	}
}

// summarizeParams renders the parameters of a call on one line, keys sorted,
// long values cut.
func summarizeParams(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for i, k := range keys {
		if i > 0 {
			sb.WriteString(" ")
		}
		v := params[k]
		if len(v) > 80 {
			v = v[:80] + "…"
		}
		sb.WriteString(k + "=" + strings.ReplaceAll(v, "\n", "\\n"))
	}
	return sb.String()
}
