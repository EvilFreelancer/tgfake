package server

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cucumber/godog"
)

func TestDiceFeature(t *testing.T) {
	suite := godog.TestSuite{
		Name: "Dice",
		ScenarioInitializer: func(sc *godog.ScenarioContext) {
			var s *stand
			var answer map[string]any
			var drawn float64

			// throw posts a /sim/message and keeps its answer.
			throw := func(body map[string]any) error {
				status, out := s.sim("POST", "/sim/message", body)
				if status != 200 {
					return fmt.Errorf("throw answered %d: %v", status, out)
				}
				answer = out
				return nil
			}
			// received polls once and returns the dice message the bot got.
			received := func(emoji string, value float64) (map[string]any, error) {
				_, body := s.call("getUpdates", nil)
				batch := updates(t, body)
				if len(batch) != 1 {
					return nil, fmt.Errorf("poll carried %v, want one message", batch)
				}
				msg, _ := batch[0]["message"].(map[string]any)
				dice, _ := msg["dice"].(map[string]any)
				if dice == nil || dice["emoji"] != emoji || dice["value"] != value {
					return nil, fmt.Errorf("message = %v, want the dice %s with the value %v", msg, emoji, value)
				}
				return msg, nil
			}

			sc.Given(`^an offline Telegram stand$`, func() {
				s = newStand(t, Options{})
			})
			sc.When(`^the person throws "([^"]*)" showing (\d+) in a group$`, func(emoji string, value int) error {
				return throw(map[string]any{"chat_type": "group", "dice": map[string]any{"emoji": emoji, "value": value}})
			})
			sc.When(`^the person throws "([^"]*)" without a value$`, func(emoji string) error {
				return throw(map[string]any{"dice": map[string]any{"emoji": emoji}})
			})
			sc.When(`^the person forwards a throw of "([^"]*)" showing (\d+) by user (\d+)$`, func(emoji string, value int, userID int64) error {
				return throw(map[string]any{
					"dice":           map[string]any{"emoji": emoji, "value": value},
					"forward_origin": map[string]any{"type": "user", "date": 1700000000, "sender_user": map[string]any{"id": userID, "is_bot": false, "first_name": "Bob"}},
				})
			})
			sc.Then(`^the bot receives the dice "([^"]*)" with the value (\d+) and no text$`, func(emoji string, value int) error {
				msg, err := received(emoji, float64(value))
				if err != nil {
					return err
				}
				if _, has := msg["text"]; has {
					return fmt.Errorf("a dice message carries text: %v", msg)
				}
				return nil
			})
			sc.Then(`^the group transcript shows the line "([^"]*)"$`, func(line string) error {
				view := s.fake.Chat(-100000004242)
				if !strings.Contains(view.Text(), line+"\n") {
					return fmt.Errorf("transcript = %q, want the line %q", view.Text(), line)
				}
				return nil
			})
			sc.Then(`^the answer names a value from (\d+) to (\d+)$`, func(low, high int) error {
				dice, _ := answer["dice"].(map[string]any)
				drawn, _ = dice["value"].(float64)
				if drawn < float64(low) || drawn > float64(high) || drawn != float64(int(drawn)) {
					return fmt.Errorf("answer = %v, want a value from %d to %d", answer, low, high)
				}
				return nil
			})
			sc.Then(`^the bot receives the dice "([^"]*)" with that value$`, func(emoji string) error {
				_, err := received(emoji, drawn)
				return err
			})
			sc.Then(`^the bot receives the dice "([^"]*)" with the value (\d+) forwarded from user (\d+)$`, func(emoji string, value int, userID int64) error {
				msg, err := received(emoji, float64(value))
				if err != nil {
					return err
				}
				origin, _ := msg["forward_origin"].(map[string]any)
				sender, _ := origin["sender_user"].(map[string]any)
				if origin["type"] != "user" || sender["id"] != float64(userID) {
					return fmt.Errorf("forward_origin = %v, want user %d", origin, userID)
				}
				return nil
			})
		},
		Options: &godog.Options{Format: "pretty", Paths: []string{"../../features/dice.feature"}, TestingT: t, Strict: true},
	}
	if suite.Run() != 0 {
		t.Fatal("dice feature failed")
	}
}
