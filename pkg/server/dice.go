package server

import (
	"math/rand/v2"
	"strconv"
	"strings"

	"github.com/EvilFreelancer/tgfake/pkg/botapi"
)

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
	if emoji := diceModifiers.Replace(raw); emoji != "" {
		return emoji
	}
	return defaultDiceEmoji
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
// when it has none or the throw is one Telegram could deliver.
func diceProblem(in IncomingMessage) string {
	if in.Dice == nil {
		return ""
	}
	if in.Text != "" || in.Mention || len(in.Entities) > 0 || in.Sticker != nil {
		return "a dice message has no text, mention, entities or sticker"
	}
	emoji := diceEmoji(in.Dice.Emoji)
	faces, ok := diceFaces[emoji]
	if !ok {
		return "dice emoji must be one of " + diceEmojiList
	}
	if in.Dice.Value < 0 || in.Dice.Value > faces {
		return "dice value of " + emoji + " must be from 1 to " + strconv.Itoa(faces)
	}
	return ""
}
