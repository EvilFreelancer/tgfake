package server

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/cucumber/godog"
)

func TestPollsFeature(t *testing.T) {
	suite := godog.TestSuite{
		Name: "Polls",
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			var s *stand
			var pollID string
			sc.Given(`^a bot has sent a poll about meeting day$`, func() error {
				s = newStand(t, Options{})
				code, body := s.call("sendPoll", url.Values{
					"chat_id": {"4242"}, "question": {"Meeting day?"}, "options": {`[{"text":"Monday"},{"text":"Friday"}]`},
					"is_anonymous": {"false"},
				})
				if code != http.StatusOK {
					return fmt.Errorf("sendPoll: %d %v", code, body)
				}
				poll := result(t, body)["poll"].(map[string]any)
				pollID = poll["id"].(string)
				return nil
			})
			sc.When(`^the person votes for Friday$`, func() error {
				code, body := s.sim("POST", "/sim/poll/vote", map[string]any{"poll_id": pollID, "option_ids": []int{1}})
				if code != http.StatusOK {
					return fmt.Errorf("vote: %d %v", code, body)
				}
				return nil
			})
			sc.Then(`^the bot receives the vote and the chat shows one vote for Friday$`, func() error {
				_, body := s.call("getUpdates", nil)
				for _, update := range updates(t, body) {
					if answer, ok := update["poll_answer"].(map[string]any); ok && answer["poll_id"] == pollID {
						poll := s.fake.Chat(4242).Messages[0].Poll
						if poll != nil && poll.TotalVoterCount == 1 && poll.Options[1].VoterCount == 1 {
							return nil
						}
					}
				}
				return fmt.Errorf("no vote for Friday: %v", body)
			})
		},
		Options: &godog.Options{Format: "pretty", Paths: []string{"../../features/polls.feature"}, TestingT: t, Strict: true},
	}
	if suite.Run() != 0 {
		t.Fatal("polls feature failed")
	}
}
