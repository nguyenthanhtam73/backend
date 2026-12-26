package dto

// AI Companion activities (/api/v1/mascot/ai-activities).

type AIFriendship struct {
	Persona     string `json:"persona"`
	Name        string `json:"name"`
	Level       int    `json:"level"`
	Points      int    `json:"points"`
	PointsAdded int    `json:"points_added"`
	// NextLevelPoints is null at the top level.
	NextLevelPoints *int `json:"next_level_points"`
	DailyPoints     int  `json:"daily_points"`
	DailyPointsCap  int  `json:"daily_points_cap"`
	LeveledUp       bool `json:"leveled_up"`
	// NewLevel is null unless this interaction reached a new level.
	NewLevel              *int  `json:"new_level"`
	MilestoneCoinsAwarded int64 `json:"milestone_coins_awarded"`
}

type AIActivitySummary struct {
	Day         string             `json:"day"`
	CoinBalance int64              `json:"coin_balance"`
	Quiz        AIQuizView         `json:"quiz"`
	LostItem    AILostItemView     `json:"lost_item"`
	WashTimer   AIWashTimerView    `json:"wash_timer"`
	Companions  []AICompanionState `json:"companions"`
	RoomVisitor AIRoomVisitorView  `json:"room_visitor"`
}

type AIQuizOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// AIQuizView leaves every answer field out until the account has answered.
type AIQuizView struct {
	Day           string         `json:"day"`
	QuestionID    string         `json:"question_id"`
	HostPersona   string         `json:"host_persona"`
	HostName      string         `json:"host_name"`
	Prompt        string         `json:"prompt"`
	Options       []AIQuizOption `json:"options"`
	Answered      bool           `json:"answered"`
	SelectedIndex *int           `json:"selected_index,omitempty"`
	Correct       *bool          `json:"correct,omitempty"`
	CorrectIndex  *int           `json:"correct_index,omitempty"`
	Explanation   string         `json:"explanation,omitempty"`
	CoinsAwarded  *int64         `json:"coins_awarded,omitempty"`
}

type AIQuizAnswerRequest struct {
	OptionIndex *int `json:"option_index"`
}

type AIQuizAnswerResponse struct {
	Day           string       `json:"day"`
	QuestionID    string       `json:"question_id"`
	HostPersona   string       `json:"host_persona"`
	SelectedIndex int          `json:"selected_index"`
	Correct       bool         `json:"correct"`
	CorrectIndex  int          `json:"correct_index"`
	Explanation   string       `json:"explanation"`
	CoinsAwarded  int64        `json:"coins_awarded"`
	CoinBalance   int64        `json:"coin_balance"`
	Friendship    AIFriendship `json:"friendship"`
}

type AILostItemView struct {
	Day          string  `json:"day"`
	ItemID       string  `json:"item_id"`
	ItemName     string  `json:"item_name"`
	OwnerPersona string  `json:"owner_persona"`
	OwnerName    string  `json:"owner_name"`
	Hint         string  `json:"hint"`
	X            float64 `json:"x"`
	Y            float64 `json:"y"`
	Claimed      bool    `json:"claimed"`
}

type AILostItemClaimResponse struct {
	Day            string       `json:"day"`
	ItemID         string       `json:"item_id"`
	ItemName       string       `json:"item_name"`
	OwnerPersona   string       `json:"owner_persona"`
	OwnerName      string       `json:"owner_name"`
	CoinsAwarded   int64        `json:"coins_awarded"`
	CoinBalance    int64        `json:"coin_balance"`
	AlreadyClaimed bool         `json:"already_claimed"`
	ReplyMessage   string       `json:"reply_message"`
	Friendship     AIFriendship `json:"friendship"`
}

type AIWashTimerView struct {
	TargetSeconds      int   `json:"target_seconds"`
	MinSeconds         int   `json:"min_seconds"`
	RewardCoins        int64 `json:"reward_coins"`
	DailyRewardClaimed bool  `json:"daily_reward_claimed"`
}

type AIWashStartRequest struct {
	Persona string `json:"persona"`
}

type AIWashCoachLine struct {
	AtSecond int    `json:"at_second"`
	Text     string `json:"text"`
}

type AIWashStartResponse struct {
	SessionID          string            `json:"session_id"`
	Persona            string            `json:"persona"`
	PersonaName        string            `json:"persona_name"`
	StartedAt          string            `json:"started_at"`
	ExpiresAt          string            `json:"expires_at"`
	TargetSeconds      int               `json:"target_seconds"`
	MinSeconds         int               `json:"min_seconds"`
	DailyRewardClaimed bool              `json:"daily_reward_claimed"`
	CoachingLines      []AIWashCoachLine `json:"coaching_lines"`
}

type AIWashCompleteRequest struct {
	SessionID string `json:"session_id"`
}

type AIWashCompleteResponse struct {
	SessionID          string       `json:"session_id"`
	Persona            string       `json:"persona"`
	Completed          bool         `json:"completed"`
	CoinsAwarded       int64        `json:"coins_awarded"`
	CoinBalance        int64        `json:"coin_balance"`
	DailyRewardClaimed bool         `json:"daily_reward_claimed"`
	ReplyMessage       string       `json:"reply_message"`
	Friendship         AIFriendship `json:"friendship"`
}

type AILook struct {
	Outfit    string `json:"outfit"`
	Hair      string `json:"hair"`
	Accessory string `json:"accessory"`
}

type AIMilestone struct {
	Level    int   `json:"level"`
	Points   int   `json:"points"`
	Coins    int64 `json:"coins"`
	Unlocked bool  `json:"unlocked"`
}

type AICompanionState struct {
	Persona         string        `json:"persona"`
	Name            string        `json:"name"`
	Gender          string        `json:"gender"`
	Look            AILook        `json:"look"`
	Level           int           `json:"level"`
	Points          int           `json:"points"`
	NextLevelPoints *int          `json:"next_level_points"`
	DailyPoints     int           `json:"daily_points"`
	DailyPointsCap  int           `json:"daily_points_cap"`
	TodayStory      string        `json:"today_story"`
	Milestones      []AIMilestone `json:"milestones"`
}

type AICompanionsResponse struct {
	Day        string             `json:"day"`
	Companions []AICompanionState `json:"companions"`
}

type AIRoomVisitorView struct {
	Day          string `json:"day"`
	Persona      string `json:"persona"`
	Name         string `json:"name"`
	Gender       string `json:"gender"`
	Look         AILook `json:"look"`
	Level        int    `json:"level"`
	Greeting     string `json:"greeting"`
	GreetedToday bool   `json:"greeted_today"`
	ReplyMessage string `json:"reply_message,omitempty"`
}

type AIRoomGreetResponse struct {
	Day            string       `json:"day"`
	Persona        string       `json:"persona"`
	Name           string       `json:"name"`
	Gender         string       `json:"gender"`
	AlreadyGreeted bool         `json:"already_greeted"`
	ReplyMessage   string       `json:"reply_message"`
	CoinsAwarded   int64        `json:"coins_awarded"`
	CoinBalance    int64        `json:"coin_balance"`
	Friendship     AIFriendship `json:"friendship"`
}
