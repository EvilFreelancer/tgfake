package botapi

// Poll is a snapshot of a Telegram poll.
type Poll struct {
	ID                    string       `json:"id"`
	Question              string       `json:"question"`
	Options               []PollOption `json:"options"`
	TotalVoterCount       int          `json:"total_voter_count"`
	IsClosed              bool         `json:"is_closed"`
	IsAnonymous           bool         `json:"is_anonymous"`
	Type                  string       `json:"type"`
	AllowsMultipleAnswers bool         `json:"allows_multiple_answers"`
	AllowsRevoting        bool         `json:"allows_revoting"`
	MembersOnly           bool         `json:"members_only"`
	CorrectOptionID       *int         `json:"correct_option_id,omitempty"`
	CorrectOptionIDs      []int        `json:"correct_option_ids,omitempty"`
	Explanation           string       `json:"explanation,omitempty"`
	Description           string       `json:"description,omitempty"`
	OpenPeriod            int64        `json:"open_period,omitempty"`
	CloseDate             int64        `json:"close_date,omitempty"`
}

type PollOption struct {
	PersistentID string `json:"persistent_id"`
	Text         string `json:"text"`
	VoterCount   int    `json:"voter_count"`
}

type PollAnswer struct {
	PollID              string   `json:"poll_id"`
	User                *User    `json:"user,omitempty"`
	OptionIDs           []int    `json:"option_ids"`
	OptionPersistentIDs []string `json:"option_persistent_ids"`
}
