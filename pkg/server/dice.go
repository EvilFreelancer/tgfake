package server

import (
	"encoding/json"
	"math/rand/v2"
	"strconv"
	"strings"

	"github.com/EvilFreelancer/tgfake/pkg/botapi"
)

// incomingDiceValue keeps the three JSON states of value apart: absent,
// explicit null and an integer.
type incomingDiceValue struct {
	supplied bool
	null     bool
	value    int
}

func (value *incomingDiceValue) UnmarshalJSON(raw []byte) error {
	value.supplied = true
	if string(raw) == "null" {
		value.null = true
		return nil
	}
	return json.Unmarshal(raw, &value.value)
}

// incomingDiceJSON is the HTTP form of a throw: unlike the wire object it
// keeps whether value was supplied, so an explicit zero or null is refused
// rather than mistaken for an omitted value.
type incomingDiceJSON struct {
	Emoji string            `json:"emoji"`
	Value incomingDiceValue `json:"value"`
}

// incomingMessageJSON shadows Dice of IncomingMessage at the outer level; the
// embedded message keeps every other field of the simulation request.
type incomingMessageJSON struct {
	IncomingMessage
	Dice *incomingDiceJSON `json:"dice,omitempty"`
}

func (in incomingMessageJSON) message() (IncomingMessage, bool, bool) {
	out := in.IncomingMessage
	supplied := false
	null := false
	if in.Dice != nil {
		out.Dice = &botapi.Dice{Emoji: in.Dice.Emoji, Value: in.Dice.Value.value}
		supplied = in.Dice.Value.supplied
		null = in.Dice.Value.null
	}
	return out, supplied, null
}

// diceFaces is the highest value of each emoji Telegram throws as a dice: a
// throw lands on a value from 1 up to it.
var diceFaces = map[string]int{"🎲": 6, "🎯": 6, "🎳": 6, "🏀": 5, "⚽": 5, "🎰": 64}

// diceEmojiList names the emoji of diceFaces for a refusal.
const diceEmojiList = "🎲 🎯 🎳 🏀 ⚽ 🎰"

// defaultDiceEmoji is the die, thrown when no emoji is named, as sendDice does.
const defaultDiceEmoji = "🎲"

// diceModifiers are the variation selectors a keyboard may add to an emoji
// (⚽️ is U+26BD U+FE0F); Telegram delivers the emoji without them.
var diceModifiers = strings.NewReplacer("︎", "", "️", "")

// diceEmoji is the emoji a throw is delivered with.
func diceEmoji(raw string) string {
	if raw == "" {
		return defaultDiceEmoji
	}
	return diceModifiers.Replace(raw)
}

// validDiceEmoji normalises the only spelling variants Telegram accepts: the
// emoji itself or the emoji with one trailing variation selector.
func validDiceEmoji(raw string) (string, bool) {
	if raw == "" {
		return defaultDiceEmoji, true
	}
	if _, ok := diceFaces[raw]; ok {
		return raw, true
	}
	for emoji := range diceFaces {
		for _, selector := range []string{"\ufe0e", "\ufe0f"} {
			if raw == emoji+selector {
				return emoji, true
			}
		}
	}
	return "", false
}

// thrownDice returns a copy of a throw as Telegram delivers it: the emoji
// without variation selectors, the die when none is named, and a zero value
// drawn from the emoji's range. A nil throw stays nil.
func thrownDice(in *botapi.Dice) *botapi.Dice {
	if in == nil {
		return nil
	}
	out := botapi.Dice{Emoji: diceEmoji(in.Emoji), Value: in.Value}
	if faces := diceFaces[out.Emoji]; out.Value == 0 && faces > 0 {
		out.Value = 1 + rand.IntN(faces)
	}
	return &out
}

// diceProblem is why the simulation API refuses the throw of a message, or ""
// when it has none or the throw is one Telegram could deliver. A missing value
// draws one; explicit zero and null are not missing values.
func diceProblem(in IncomingMessage, valueSupplied, valueNull bool) string {
	if in.Dice == nil {
		return ""
	}
	if in.Text != "" || in.Mention || len(in.Entities) > 0 || in.Sticker != nil {
		return "a dice message has no text, mention, entities or sticker"
	}
	if valueNull {
		return "dice value must be an integer"
	}
	emoji, valid := validDiceEmoji(in.Dice.Emoji)
	if !valid {
		return "dice emoji must be one of " + diceEmojiList
	}
	faces := diceFaces[emoji]
	if in.Dice.Value < 0 || in.Dice.Value > faces || (valueSupplied && in.Dice.Value == 0) {
		return "dice value of " + emoji + " must be from 1 to " + strconv.Itoa(faces)
	}
	return ""
}
