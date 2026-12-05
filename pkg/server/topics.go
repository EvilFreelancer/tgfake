package server

import (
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
	name := strings.TrimSpace(params.Get("name"))
	if name == "" {
		return topic, "Bad Request: name must be non-empty"
	}
	if utf8.RuneCountInString(name) > 128 {
		return topic, "Bad Request: topic name is too long"
	}
	color := 0x6FB9F0
	if params.Has("icon_color") {
		color, _ = strconv.Atoi(params.Get("icon_color"))
		switch color {
		case 0x6FB9F0, 0xFFD67E, 0xCB86DB, 0x8EEE98, 0xFF93B2, 0xFB6F5F:
		default:
			return topic, "Bad Request: invalid icon color specified"
		}
	}
	thread := c.nextTopicIDLocked()
	emoji := params.Get("icon_custom_emoji_id")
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
