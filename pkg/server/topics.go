package server

import (
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/EvilFreelancer/tgfake/pkg/botapi"
)

func (s *Server) createForumTopic(w http.ResponseWriter, method string, params url.Values) {
	s.mu.Lock()
	topic, problem := s.createForumTopicLocked(params)
	s.mu.Unlock()
	if problem != "" {
		s.writeError(w, method, params, 400, problem, 0)
		return
	}
	s.writeResult(w, method, params, topic)
}

func (s *Server) createForumTopicLocked(params url.Values) (botapi.ForumTopic, string) {
	var topic botapi.ForumTopic
	ref := params.Get("chat_id")
	if ref == "" {
		return topic, "Bad Request: chat_id is empty"
	}
	id, ok := chatIDOf(params)
	if !ok {
		id, _ = s.chatByUsernameLocked(ref)
	}
	c := s.chats[id]
	if c == nil {
		return topic, "Bad Request: chat not found"
	}
	if c.typ != "supergroup" || c.info["is_forum"] != true {
		return topic, "Bad Request: the chat is not a forum"
	}
	if problem := s.moderationRightsProblemLocked(c, "createforumtopic"); problem != "" {
		return topic, problem
	}
	// The Bot API server cleans the name as a request string before TDLib
	// reads it as a title, so both passes apply.
	name := cleanTopicName(cleanTopicInputString(params.Get("name")))
	if name == "" {
		return topic, "Bad Request: name must be non-empty"
	}
	if utf8.RuneCountInString(name) > 128 {
		return topic, "Bad Request: topic name is too long"
	}
	color := 0x6FB9F0
	if raw := params.Get("icon_color"); raw != "" {
		// The Bot API server hands icon_color to TDLib as it is, and reads it
		// there as a number; zero, which a value that is not a number also
		// gives, means no color was chosen and the stand shows its own.
		value := int32(topicInteger(raw))
		if value != 0 {
			switch value {
			case 0x6FB9F0, 0xFFD67E, 0xCB86DB, 0x8EEE98, 0xFF93B2, 0xFB6F5F:
			default:
				return topic, "Bad Request: invalid icon color specified"
			}
			color = int(value)
		}
	}
	thread := c.nextTopicIDLocked()
	emoji := ""
	if raw := params.Get("icon_custom_emoji_id"); raw != "" {
		// TDLib reads the field as a number, and zero there means no custom
		// emoji: the Bot API leaves the field out of what it answers.
		if id := topicInteger(raw); id != 0 {
			emoji = strconv.FormatInt(id, 10)
		}
	}
	msg := botapi.Message{
		Chat: c.wire(), From: s.botUser(), Date: s.now().Unix(),
		MessageThreadID: thread, IsTopicMessage: true,
		ForumTopicCreated: &botapi.ForumTopicCreated{Name: name, IconColor: color, IconCustomEmojiID: emoji},
	}
	c.nextMsgID = thread - 1
	stored := c.appendLocked(&msg, true, "", false)
	s.pushUpdateLocked(botapi.Update{Message: stored.clone()})
	return botapi.ForumTopic{MessageThreadID: thread, Name: name, IconColor: color, IconCustomEmojiID: emoji}, ""
}

// cleanTopicInputString is clean_input_string of TDLib's misc.cpp, the pass the
// Bot API server runs over a request string before TDLib reads it as a title:
// control characters and the ASCII space become spaces, a carriage return and
// the invisible separators U+2028 to U+202E and the combining vertical lines
// are dropped, and in a run of directional marks only the last mark stays. A
// string that is not valid UTF-8, which upstream refuses, is left alone.
func cleanTopicInputString(str string) string {
	if !utf8.ValidString(str) {
		return str
	}
	// The server-side limit of the pass, leaving room for the bytes of a
	// character it may not cut in half.
	const limit = 35000 - 3
	out := make([]byte, 0, len(str))
	for pos := 0; pos < len(str); pos++ {
		c := str[pos]
		if c == '\r' {
			continue
		}
		if c < ' ' || c == ' ' {
			if c != '\n' {
				c = ' '
			}
			out = append(out, c)
			continue
		}
		if c == 0xe2 && pos+2 < len(str) && str[pos+1] == 0x80 && str[pos+2] >= 0xa8 && str[pos+2] <= 0xae {
			pos += 2
			continue
		}
		if c == 0xcc && pos+1 < len(str) && (str[pos+1] == 0xb3 || str[pos+1] == 0xbf || str[pos+1] == 0x8a) {
			pos++
			continue
		}
		out = append(out, c)
		if len(out) >= limit && out[len(out)-1]&0xc0 != 0x80 {
			out = out[:len(out)-1]
			break
		}
	}
	for pos := 0; pos+2 < len(out); pos++ {
		if out[pos] != 0xe2 || out[pos+1] != 0x80 || (out[pos+2] != 0x8e && out[pos+2] != 0x8f) {
			continue
		}
		for pos+5 < len(out) && out[pos+3] == 0xe2 && out[pos+4] == 0x80 && (out[pos+5] == 0x8e || out[pos+5] == 0x8f) {
			out[pos+2] = 0x8c
			pos += 3
		}
		pos += 2
	}
	return string(out)
}

// topicInteger is td::to_integer of tdutils, the reader of the numeric arguments
// of a request: an optional leading minus and then the leading decimal digits,
// so a leading plus, a word or an empty string is zero, while a value with
// trailing characters keeps the digits it starts with. It wraps on overflow the
// way the unsigned accumulation there wraps.
func topicInteger(str string) int64 {
	negative := strings.HasPrefix(str, "-")
	if negative {
		str = str[1:]
	}
	var value uint64
	for i := 0; i < len(str) && str[i] >= '0' && str[i] <= '9'; i++ {
		value = value*10 + uint64(str[i]-'0')
	}
	if value > math.MaxInt64 {
		value = ^value + 1
		negative = !negative
		if value > math.MaxInt64 {
			return math.MinInt64
		}
	}
	if negative {
		return -int64(value)
	}
	return int64(value)
}

// cleanTopicName is clean_name of TDLib's misc.cpp: the space characters TDLib
// treats as blanks become a space, a name with nothing visible left becomes an
// empty string, and runs of spaces, newlines and non-breaking spaces collapse
// into one space before the name is trimmed.
func cleanTopicName(name string) string {
	var mapped strings.Builder
	for _, r := range name {
		if topicSpaceCharacter(r) {
			mapped.WriteRune(' ')
			continue
		}
		mapped.WriteRune(r)
	}
	trimmed := strings.TrimSpace(mapped.String())
	visible := false
	for _, r := range trimmed {
		if r != ' ' && r != '\n' && r != '\u00a0' && (r < '\u200b' || r > '\u200f') && r != '\u202e' && r != '\ufeff' {
			visible = true
			break
		}
	}
	if !visible {
		return ""
	}
	var out strings.Builder
	previousSpace := false
	for _, r := range trimmed {
		if r == ' ' || r == '\n' || r == '\u00a0' {
			if !previousSpace {
				out.WriteRune(' ')
				previousSpace = true
			}
			continue
		}
		out.WriteRune(r)
		previousSpace = false
	}
	return strings.TrimSpace(out.String())
}

// topicSpaceCharacter reports the code points strip_empty_characters in TDLib
// treats as spaces. U+202E is left alone there unless RIGHT-TO-LEFT OVERRIDE
// stripping is asked for, which clean_name does not.
func topicSpaceCharacter(r rune) bool {
	switch r {
	case '\u1680', '\u180e', '\u2000', '\u2001', '\u2002', '\u2003', '\u2004',
		'\u2005', '\u2006', '\u2007', '\u2008', '\u2009', '\u200a', '\u202f',
		'\u205f', '\u2800', '\u3000', '\ufffc':
		return true
	}
	// The tag characters U+E0000-U+E007F are blanks for TDLib as well.
	return r >= '\U000E0000' && r <= '\U000E007F'
}

// The creation message opens the thread. Skip General (1) and IDs already
// used by synthetic messages or drafts, including messages since deleted.
func (c *chatState) nextTopicIDLocked() int {
	candidate := max(2, c.nextMsgID+1)
	occupied := map[int]bool{}
	for _, m := range c.messages {
		if m.msg.MessageThreadID >= candidate {
			occupied[m.msg.MessageThreadID] = true
		}
	}
	for _, d := range c.drafts {
		occupied[d.threadID] = true
	}
	for occupied[candidate] {
		candidate++
	}
	return candidate
}
