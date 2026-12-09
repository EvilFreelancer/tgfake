package server

import (
	"net/http"
	"net/url"
	"testing"
	"time"
)

func TestPoll_VoteChangeRetractionAndStop(t *testing.T) {
	s := newStand(t, Options{})
	s.fake.SetAllowedUpdates([]string{"poll", "poll_answer"})
	status, body := s.call("sendPoll", url.Values{
		"chat_id": {"4242"}, "question": {"Next meetup?"}, "options": {`["Tuesday",{"text":"Friday"}]`},
		"is_anonymous": {"false"}, "allows_multiple_answers": {"true"},
	})
	if status != http.StatusOK {
		t.Fatalf("sendPoll: %d %v", status, body)
	}
	poll := result(t, body)["poll"].(map[string]any)
	id := poll["id"].(string)
	vote := func(userID int, choices []int, want int) {
		t.Helper()
		code, body := s.sim("POST", "/sim/poll/vote", map[string]any{
			"poll_id": id, "user_id": userID, "option_ids": choices,
		})
		if code != want {
			t.Fatalf("vote %d %v: %d %v, want %d", userID, choices, code, body, want)
		}
	}
	vote(81, []int{0}, http.StatusOK)
	vote(81, []int{1}, http.StatusOK)
	vote(82, []int{1, 0}, http.StatusOK)
	vote(82, []int{0, 0}, http.StatusBadRequest)
	vote(82, []int{}, http.StatusOK)
	status, body = s.call("stopPoll", url.Values{"chat_id": {"4242"}, "message_id": {"1"}})
	if status != http.StatusOK {
		t.Fatalf("stopPoll: %d %v", status, body)
	}
	poll = result(t, body)
	if poll["is_closed"] != true || poll["total_voter_count"] != float64(1) {
		t.Fatalf("final poll: %v", poll)
	}
	options := poll["options"].([]any)
	if options[0].(map[string]any)["voter_count"] != float64(0) || options[1].(map[string]any)["voter_count"] != float64(1) {
		t.Fatalf("voter counts: %v", options)
	}
	vote(82, []int{1}, http.StatusConflict)
	_, body = s.call("getUpdates", nil)
	answers := 0
	for _, update := range updates(t, body) {
		if a, ok := update["poll_answer"].(map[string]any); ok {
			answers++
			if a["poll_id"] != id || len(a["option_ids"].([]any)) != len(a["option_persistent_ids"].([]any)) {
				t.Fatalf("answer: %v", a)
			}
			if answers == 4 && (a["user"].(map[string]any)["id"] != float64(82) || len(a["option_ids"].([]any)) != 0) {
				t.Fatalf("retraction: %v", a)
			}
		}
	}
	if answers != 4 {
		t.Fatalf("received %d answers, want 4", answers)
	}
}

func TestPoll_AnonymousAndTimedClosure(t *testing.T) {
	s := newStand(t, Options{Now: func() time.Time { return time.Unix(1700000000, 0) }})
	status, body := s.call("sendPoll", url.Values{
		"chat_id": {"4242"}, "question": {"Next meetup?"}, "options": {`["Tuesday","Friday"]`}, "open_period": {"5"},
	})
	if status != http.StatusOK {
		t.Fatalf("sendPoll: %d %v", status, body)
	}
	poll := result(t, body)["poll"].(map[string]any)
	if poll["is_anonymous"] != true || poll["close_date"] != float64(1700000005) {
		t.Fatalf("poll: %v", poll)
	}
	if status, body := s.sim("POST", "/sim/poll/vote", map[string]any{"poll_id": poll["id"], "option_ids": []int{0}}); status != http.StatusOK {
		t.Fatalf("vote: %d %v", status, body)
	}
	if status, body := s.sim("POST", "/sim/clock/advance", map[string]any{"seconds": 5}); status != http.StatusOK {
		t.Fatalf("advance: %d %v", status, body)
	}
	_, body = s.call("getUpdates", nil)
	got := updates(t, body)
	if len(got) != 2 || got[0]["poll_answer"] != nil || got[0]["poll"].(map[string]any)["is_closed"] != false ||
		got[1]["poll"].(map[string]any)["is_closed"] != true {
		t.Fatalf("expected only aggregate and closing snapshots: %v", got)
	}
}

func TestPoll_QuizAndForward(t *testing.T) {
	s := newStand(t, Options{})
	status, body := s.call("sendPoll", url.Values{
		"chat_id": {"4242"}, "question": {"Capital of Canada?"}, "options": {`["Ottawa","Vancouver"]`},
		"type": {"quiz"}, "correct_option_ids": {"[0]"},
	})
	if status != http.StatusOK {
		t.Fatalf("sendPoll: %d %v", status, body)
	}
	poll := result(t, body)["poll"].(map[string]any)
	if poll["correct_option_id"] != float64(0) || poll["allows_revoting"] != false {
		t.Fatalf("quiz: %v", poll)
	}
	status, body = s.call("forwardMessage", url.Values{
		"chat_id": {"-100"}, "from_chat_id": {"4242"}, "message_id": {"1"},
	})
	if status != http.StatusOK {
		t.Fatalf("forwardMessage: %d %v", status, body)
	}
	forwarded := result(t, body)["poll"].(map[string]any)
	if forwarded["id"] != poll["id"] || forwarded["correct_option_ids"] != nil {
		t.Fatalf("forwarded quiz: %v", forwarded)
	}
	status, body = s.sim("POST", "/sim/poll/vote", map[string]any{"poll_id": poll["id"], "option_ids": []int{0}})
	if status != http.StatusOK || s.fake.Chat(-100).Messages[0].Poll.TotalVoterCount != 1 {
		t.Fatalf("forwarded quiz did not update: %d %v", status, body)
	}
	if status, body := s.sim("POST", "/sim/poll/vote", map[string]any{"poll_id": poll["id"], "option_ids": []int{1}}); status != http.StatusConflict {
		t.Fatalf("quiz allowed a second vote: %d %v", status, body)
	}
}
