package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/EvilFreelancer/tgfake/pkg/botapi"
)

type pollState struct {
	poll     *botapi.Poll
	votes    map[int64][]int
	sequence int
	original *storedMessage
}

func (s *Server) sendPoll(w http.ResponseWriter, method string, params url.Values) {
	chatID, ok := chatIDOf(params)
	if !ok {
		s.writeError(w, method, params, http.StatusBadRequest, "Bad Request: chat_id is empty", 0)
		return
	}
	poll, problem := readPoll(params, s.now().Unix())
	if problem != "" {
		s.writeError(w, method, params, http.StatusBadRequest, problem, 0)
		return
	}
	markup, problem := s.keyboardFor(chatID, params)
	if problem != "" {
		s.writeError(w, method, params, http.StatusBadRequest, problem, 0)
		return
	}
	s.mu.Lock()
	chat := s.ensureChatLocked(chatID, "", "", nil)
	quoted, problem := replyTargetLocked(chat, params)
	if problem != "" {
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, problem, 0)
		return
	}
	msg := &botapi.Message{
		From: s.botUser(), Chat: chat.wire(), Date: s.now().Unix(), Poll: &poll,
		ReplyToMessage: quoted, ReplyMarkup: markup, HasProtectedContent: truthy(params.Get("protect_content")),
	}
	chat.placeInTopic(msg, params)
	stored := chat.appendLocked(msg, true, "", false)
	chat.applyReplyMarkupLocked(params.Get("reply_markup"), stored)
	s.registerPollLocked(stored)
	result := stored.clone()
	s.mu.Unlock()
	s.writeResult(w, method, params, result)
}

func readPoll(params url.Values, now int64) (botapi.Poll, string) {
	poll := botapi.Poll{
		Question: strings.TrimSpace(params.Get("question")), Description: params.Get("description"),
		Type: params.Get("type"), AllowsMultipleAnswers: truthy(params.Get("allows_multiple_answers")),
		IsAnonymous: !params.Has("is_anonymous") || truthy(params.Get("is_anonymous")),
		IsClosed:    truthy(params.Get("is_closed")),
	}
	if poll.Type == "" {
		poll.Type = "regular"
	}
	poll.AllowsRevoting = poll.Type == "regular"
	if params.Has("allows_revoting") {
		poll.AllowsRevoting = truthy(params.Get("allows_revoting"))
	}
	options, problem := readPollOptions(params.Get("options"))
	if problem != "" {
		return poll, problem
	}
	poll.Options = options
	switch {
	case poll.Question == "":
		return poll, "Bad Request: poll question must be non-empty"
	case utf8.RuneCountInString(poll.Question) > 300:
		return poll, "Bad Request: poll question is too long"
	case utf8.RuneCountInString(poll.Description) > 1024:
		return poll, "Bad Request: poll description is too long"
	case poll.Type != "regular" && poll.Type != "quiz":
		return poll, "Bad Request: unsupported poll type specified"
	}
	if poll.Type == "quiz" {
		if problem := readQuiz(params, &poll); problem != "" {
			return poll, problem
		}
	}

	open, closeDate := integerOf(params.Get("open_period")), integerOf(params.Get("close_date"))
	if open != 0 && closeDate != 0 {
		return poll, "Bad Request: poll open period and close date can't be specified together"
	}
	if closeDate != 0 {
		open = closeDate - now
	}
	if (open != 0 || closeDate != 0) && (open < 5 || open > 2628000) {
		return poll, "Bad Request: invalid poll open period"
	}
	if open > 0 {
		poll.OpenPeriod, poll.CloseDate = open, now+open
	}
	return poll, ""
}

func readPollOptions(raw string) ([]botapi.PollOption, string) {
	if !json.Valid([]byte(raw)) {
		return nil, "Bad Request: can't parse options JSON object"
	}
	var entries []json.RawMessage
	if json.Unmarshal([]byte(raw), &entries) != nil || entries == nil {
		return nil, "Bad Request: expected an Array of InputPollOption"
	}
	if len(entries) == 0 || len(entries) > 12 {
		return nil, "Bad Request: invalid number of poll options"
	}
	options := make([]botapi.PollOption, len(entries))
	for i, value := range entries {
		var label string
		if json.Unmarshal(value, &label) != nil {
			var object map[string]json.RawMessage
			if json.Unmarshal(value, &object) != nil || object == nil {
				return nil, "Bad Request: can't parse InputPollOption: expected InputPollOption to be an Object"
			}
			var problem string
			label, problem = jsonStringField(object, "text")
			if problem != "" {
				return nil, "Bad Request: can't parse InputPollOption: " + problem
			}
		}
		label = strings.TrimSpace(label)
		if label == "" || utf8.RuneCountInString(label) > 100 {
			return nil, "Bad Request: poll option text must have 1 to 100 characters"
		}
		options[i] = botapi.PollOption{Text: label, PersistentID: strconv.Itoa(i)}
	}
	return options, ""
}

func readQuiz(params url.Values, poll *botapi.Poll) string {
	if params.Has("correct_option_ids") {
		if json.Unmarshal([]byte(params.Get("correct_option_ids")), &poll.CorrectOptionIDs) != nil {
			return "Bad Request: can't parse correct option identifiers JSON object"
		}
	} else if params.Has("correct_option_id") {
		id, err := strconv.Atoi(params.Get("correct_option_id"))
		if err != nil {
			return "Bad Request: wrong quiz correct_option_id"
		}
		poll.CorrectOptionIDs = []int{id}
	}
	if len(poll.CorrectOptionIDs) == 0 {
		return "Bad Request: correct quiz option list must be non-empty"
	}
	for i, id := range poll.CorrectOptionIDs {
		if i > 0 && poll.CorrectOptionIDs[i-1] >= id {
			return "Bad Request: correct quiz option list must be increasing"
		}
		if id < 0 || id >= len(poll.Options) {
			return "Bad Request: wrong quiz correct_option_id"
		}
	}
	if len(poll.CorrectOptionIDs) == 1 {
		poll.CorrectOptionID = copyPointer(&poll.CorrectOptionIDs[0])
	}
	poll.Explanation = params.Get("explanation")
	if utf8.RuneCountInString(poll.Explanation) > 200 || strings.Count(poll.Explanation, "\n") > 2 {
		return "Bad Request: poll explanation is too long"
	}
	return ""
}

func (s *Server) registerPollLocked(message *storedMessage) {
	s.nextPoll++
	poll := message.msg.Poll
	poll.ID = strconv.Itoa(s.nextPoll)
	s.polls[poll.ID] = &pollState{poll: poll, votes: map[int64][]int{}, sequence: s.nextPoll, original: message}
	if poll.CloseDate != 0 && !poll.IsClosed {
		s.refreshPollTimersLocked()
	}
}

func (s *Server) stopPoll(w http.ResponseWriter, method string, params url.Values) {
	s.mu.Lock()
	chatID, _ := chatIDOf(params)
	if chatID == 0 {
		chatID, _ = s.chatByUsernameLocked(params.Get("chat_id"))
	}
	var target *storedMessage
	if chat := s.chats[chatID]; chat != nil {
		target = chat.byID[atoi(params.Get("message_id"))]
	}
	problem := ""
	var state *pollState
	switch {
	case chatID == 0:
		problem = "Bad Request: chat not found"
	case target == nil || target.deleted:
		problem = "Bad Request: message with poll to stop not found"
	case target.msg.Poll == nil:
		problem = "Bad Request: message is not a poll"
	default:
		state = s.polls[target.msg.Poll.ID]
		if state == nil || state.original != target {
			problem = "Bad Request: message can't be edited"
		} else if state.poll.IsClosed || (state.poll.CloseDate != 0 && state.poll.CloseDate <= s.now().Unix()) {
			problem = "Bad Request: poll has already been closed"
		}
	}
	if problem == "" && params.Has("reply_markup") {
		var markup *botapi.InlineKeyboardMarkup
		markup, problem = parseKeyboard(params.Get("reply_markup"))
		if problem == "" {
			problem = validateKeyboard(markup, target.msg.Chat.Type, false)
		}
		if problem == "" {
			target.msg.ReplyMarkup = markup
		}
	}
	if problem != "" {
		s.mu.Unlock()
		s.writeError(w, method, params, http.StatusBadRequest, problem, 0)
		return
	}
	s.closePollLocked(state)
	if state.poll.CloseDate != 0 {
		s.refreshPollTimersLocked()
	}
	result := snapshotPoll(state.poll)
	s.mu.Unlock()
	s.writeResult(w, method, params, result)
}

func (s *Server) relayPollLocked(original, target *storedMessage, forward bool) {
	if forward {
		target.msg.Poll = original.msg.Poll
		return
	}
	poll := snapshotPoll(original.msg.Poll)
	poll.TotalVoterCount = 0
	for i := range poll.Options {
		poll.Options[i].VoterCount = 0
	}
	if !poll.IsClosed && poll.OpenPeriod != 0 {
		poll.CloseDate = s.now().Unix() + poll.OpenPeriod
	}
	target.msg.Poll = poll
	s.registerPollLocked(target)
}

func snapshotPoll(poll *botapi.Poll) *botapi.Poll {
	if poll == nil {
		return nil
	}
	snapshot := *poll
	snapshot.Options = slices.Clone(poll.Options)
	snapshot.CorrectOptionID = copyPointer(poll.CorrectOptionID)
	snapshot.CorrectOptionIDs = slices.Clone(poll.CorrectOptionIDs)
	return &snapshot
}

func (s *Server) simPollVote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PollID    string `json:"poll_id"`
		UserID    int64  `json:"user_id"`
		Username  string `json:"username"`
		FirstName string `json:"first_name"`
		OptionIDs []int  `json:"option_ids"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.OptionIDs == nil || in.UserID < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "option_ids and a valid user_id are required"})
		return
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
	user := botapi.User{ID: in.UserID, Username: in.Username, FirstName: in.FirstName}
	s.mu.Lock()
	status, payload := s.votePollLocked(in.PollID, user, in.OptionIDs)
	s.mu.Unlock()
	writeJSON(w, status, payload)
}

func (s *Server) votePollLocked(id string, user botapi.User, options []int) (int, map[string]any) {
	state := s.polls[id]
	if state == nil || state.original.deleted {
		return http.StatusNotFound, map[string]any{"error": "poll not found"}
	}
	poll := state.poll
	if poll.IsClosed || (poll.CloseDate != 0 && poll.CloseDate <= s.now().Unix()) {
		return http.StatusConflict, map[string]any{"error": "poll is closed"}
	}
	slices.Sort(options)
	if len(options) > 1 && !poll.AllowsMultipleAnswers {
		return http.StatusBadRequest, map[string]any{"error": "poll accepts one choice"}
	}
	for i, option := range options {
		if option < 0 || option >= len(poll.Options) || (i > 0 && options[i-1] == option) {
			return http.StatusBadRequest, map[string]any{"error": "option_ids must be distinct valid option indexes"}
		}
	}
	old := state.votes[user.ID]
	if slices.Equal(old, options) {
		return http.StatusOK, map[string]any{"poll": snapshotPoll(poll)}
	}
	if len(old) > 0 && !poll.AllowsRevoting {
		return http.StatusConflict, map[string]any{"error": "poll does not allow revoting"}
	}
	for _, option := range old {
		poll.Options[option].VoterCount--
	}
	persistent := make([]string, len(options))
	for i, option := range options {
		poll.Options[option].VoterCount++
		persistent[i] = poll.Options[option].PersistentID
	}
	if len(options) == 0 {
		delete(state.votes, user.ID)
	} else {
		state.votes[user.ID] = options
	}
	poll.TotalVoterCount = len(state.votes)
	if !poll.IsAnonymous {
		s.pushUpdateLocked(botapi.Update{PollAnswer: &botapi.PollAnswer{
			PollID: id, User: &user, OptionIDs: options, OptionPersistentIDs: persistent,
		}})
	}
	snapshot := snapshotPoll(poll)
	updateID := s.pushUpdateLocked(botapi.Update{Poll: snapshot})
	return http.StatusOK, map[string]any{"update_id": updateID, "poll": snapshot}
}

func (s *Server) closePollLocked(state *pollState) {
	state.poll.IsClosed = true
	state.votes = nil
	s.pushUpdateLocked(botapi.Update{Poll: snapshotPoll(state.poll)})
}

func (s *Server) cancelPollTimerLocked() {
	if s.pollTimer != nil {
		s.pollTimer.Stop()
		s.pollTimer = nil
	}
}

func (s *Server) refreshPollTimers() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshPollTimersLocked()
}

// Keep one timer for the earliest live deadline. Advancing the simulation
// clock flushes due polls immediately in deadline and creation order.
func (s *Server) refreshPollTimersLocked() {
	s.cancelPollTimerLocked()
	if s.closed() {
		return
	}
	now := s.now()
	var due []*pollState
	var next int64
	for _, state := range s.polls {
		poll := state.poll
		if poll.IsClosed || poll.CloseDate == 0 {
			continue
		}
		if poll.CloseDate <= now.Unix() {
			due = append(due, state)
		} else if next == 0 || poll.CloseDate < next {
			next = poll.CloseDate
		}
	}
	sort.Slice(due, func(i, j int) bool {
		a, b := due[i], due[j]
		if a.poll.CloseDate != b.poll.CloseDate {
			return a.poll.CloseDate < b.poll.CloseDate
		}
		return a.sequence < b.sequence
	})
	for _, state := range due {
		s.closePollLocked(state)
	}
	if next != 0 {
		s.pollTimer = time.AfterFunc(time.Unix(next, 0).Sub(now), s.refreshPollTimers)
	}
}
