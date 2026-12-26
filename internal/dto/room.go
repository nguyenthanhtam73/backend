package dto

// RoomMemberCare is one person on a Bé Da room list or the diligence board.
// Nickname is the room persona. CareStreak is consecutive Asia/Ho_Chi_Minh
// days on which at least one session (morning or evening) was fully done.
// Today counts when that day is complete; otherwise the run is counted
// through yesterday. The value is 0 when neither today nor yesterday is
// complete. Finishing both sessions is the glow point bonus, not a second
// streak day.
// No account id, email, glow level, or check-in streak is included.
//
// The room's AI buddy is also listed on the room itself (never on the board),
// with care_streak 0 and the fields under RoomAIBuddy.
type RoomMemberCare struct {
	Nickname   string `json:"nickname"`
	CareStreak int    `json:"care_streak"`
	*RoomAIBuddy
}

// RoomAIBuddy marks a room's AI companion and says how to draw it now.
// The outfit, hair, and accessory follow Asia/Ho_Chi_Minh time.
type RoomAIBuddy struct {
	Kind      string `json:"kind"`
	IsBot     bool   `json:"is_bot"`
	Persona   string `json:"persona"`
	Gender    string `json:"gender"`
	Outfit    string `json:"outfit"`
	Hair      string `json:"hair"`
	Accessory string `json:"accessory"`
}

// RoomBoardResponse is GET /api/v1/mascot/rooms/:code/board.
// Members are sorted by care_streak descending, then nickname ascending
// (Unicode code point order). Equal nickname and streak keep join order.
type RoomBoardResponse struct {
	Members []RoomMemberCare `json:"members"`
}
