// Package lobby is the in-memory Bé Da shared lobby (Sảnh chung) and the
// live presence of an invite room (phòng).
//
// Room membership is decided by RoomGate. This package does not write the
// database. Wire messages are JSON text frames. Session ids are random per
// connection and are not account ids. The hub never puts an email, photo,
// display name, level, or point total on the wire. Room hello and presence
// add care_streak, the consecutive full-routine day count.
//
// AI companions (is_bot, kind "ai") are scripted Bé Da the server adds to
// Hall 1 and to a room that has a buddy. They are never counted in counts,
// count, or any cap.
//
// A lobby session may invite another session in the same hall into its own
// shared tree room. The invite frames name people by session id and by the
// public Person fields. The room code is sent only to the invitee, and only
// after an accept has joined them.
package lobby

import (
	"fmt"
	"strings"
	"time"
)

const (
	// ProtocolVersion is the current client/server message version.
	ProtocolVersion = 1

	// PublicPath is the WebSocket route on the API origin.
	// Full URL: wss://api.dadiary.vn/api/v1/mascot/lobby/ws
	PublicPath = "/api/v1/mascot/lobby/ws"

	// Route is the path registered on the /api/v1 group.
	Route = "/mascot/lobby/ws"

	// HallsRoute is GET open Sảnh occupancy for the hall switcher.
	HallsRoute = "/mascot/lobby/halls"

	// HallsPath is the full REST path on the API origin.
	HallsPath = "/api/v1/mascot/lobby/halls"

	// SwitchCooldown is the minimum gap between successful hall switches.
	SwitchCooldown = 3 * time.Second

	// MateCacheTTL is how long room-mate ids stay in memory between lookups.
	MateCacheTTL = 20 * time.Second

	// AccessCookie is the browser cookie that carries the same access JWT
	// Android sends as Authorization: Bearer. The access_token cookie name
	// is accepted too. Browsers do not pass the token on the query string.
	AccessCookie = "dadiary_access_token"

	// LobbyCap is how many people one Sảnh holds, including someone in the
	// 30s disconnect grace.
	LobbyCap = 28

	// MaxHalls is the most Sảnh numbers the process will open.
	MaxHalls = 64

	// Grace is how long a disconnected person stays in the hall.
	Grace = 30 * time.Second

	// FlushEvery is the broadcast period. 250ms is 4 Hz, inside the 2–4 Hz band.
	FlushEvery = 250 * time.Millisecond

	// MessagesPerSec is the per-connection budget for client text frames.
	// leave is exempt so a client can always exit. The window is rolling.
	MessagesPerSec = 2

	// MaxMessageBytes is the largest accepted client text frame.
	MaxMessageBytes = 4096

	// MaxNicknameRunes is the trimmed nickname length.
	MaxNicknameRunes = 24

	// MaxHide is the most session ids a connection may hide.
	MaxHide = 64

	// SessionIDLen is the random per-connection id length.
	SessionIDLen = 12

	// PingEvery is the server WebSocket ping period.
	PingEvery = 20 * time.Second

	// PongWait is how long the server waits for a pong or any client frame
	// before treating the socket as dead. The 30s grace starts after that.
	PongWait = 45 * time.Second

	// RoomCap is how many people one invite room holds, including someone
	// in the 30s disconnect grace. It is not how many days the room lasts.
	// That length is domain.MascotRoomDuration. RoomCodeLen is the invite
	// code length. RoomCodeAlphabet has no 0, O, 1, or I.
	RoomCap          = 8
	RoomCodeLen      = 6
	RoomCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	RoomInviteURL    = "https://dadiary.vn/be-da/phong/{code}"

	// GestureMinInterval is the smallest gap between room gestures for one
	// account. GesturePerMinute is the cap inside a rolling minute.
	// wave, heart, cheer, and poke spend this budget. A frame over the cap
	// is rate_limited and is not broadcast.
	GestureMinInterval = 2 * time.Second
	GesturePerMinute   = 20

	// InviteTTL is how long a lobby room invite can be answered.
	InviteTTL = 60 * time.Second

	// InviteCooldown is the minimum gap between invites from one account to
	// another. InvitesPerMinute is the cap on one account's invites inside a
	// rolling minute. Both survive a reconnect and a hall switch.
	InviteCooldown   = 60 * time.Second
	InvitesPerMinute = 5
)

// Client ops.
const (
	OpJoin       = "join"
	OpMoveTo     = "move-to"
	OpWave       = "wave"
	OpHeart      = "heart"
	OpCheer      = "cheer"
	OpPoke       = "poke"
	OpCompliment = "compliment"
	OpSwitch     = "switch"
	OpHide       = "hide"
	OpLeave      = "leave"
	OpNudge      = "nudge"

	// OpInvite asks a lobby session into the sender's room. OpInviteReply
	// answers with decision "accept" or "decline". Both are lobby frames.
	OpInvite      = "invite"
	OpInviteReply = "invite-reply"
)

// Invite reply decisions.
const (
	DecisionAccept  = "accept"
	DecisionDecline = "decline"
)

// Server ops. tree_watered and tree_level_up are queued by the server.
// A client frame with those ops is rejected.
const (
	OpHello       = "hello"
	OpTick        = "tick"
	OpLobbyFull   = "lobby_full"
	OpError       = "error"
	OpBye         = "bye"
	OpReplaced    = "replaced"
	OpTreeWatered = "tree_watered"
	OpTreeLevelUp = "tree_level_up"

	// OpInviteSent acknowledges the inviter. OpInviteReceived is the invitee's
	// popup. OpInviteJoined carries the room code to the invitee after an
	// accept. OpInviteAccepted and OpInviteDeclined tell the inviter.
	OpInviteSent     = "invite_sent"
	OpInviteReceived = "invite_received"
	OpInviteJoined   = "invite_joined"
	OpInviteAccepted = "invite_accepted"
	OpInviteDeclined = "invite_declined"

	// OpAIGift tells one person, privately, that today's companion xu was paid.
	OpAIGift = "ai_gift"
	// OpAIFriendship tells one person, privately, that greeting a companion
	// grew their friendship.
	OpAIFriendship = "ai_friendship"
)

// Error codes on op "error".
const (
	CodeRateLimited        = "rate_limited"
	CodeNicknameRejected   = "nickname_rejected"
	CodeBadMessage         = "bad_message"
	CodeNotJoined          = "not_joined"
	CodeNotAvailable       = "not_available"
	CodeUnsupportedVersion = "unsupported_version"
	CodeInvalidLobby       = "invalid_lobby"
	CodeSwitchCooldown     = "switch_cooldown"
	CodeUnknownTarget      = "unknown_target"
	CodeRoomFull           = "room_full"
	CodeRoomNotFound       = "room_not_found"
	CodeRoomEnded          = "room_ended"
	CodeNotMember          = "not_a_member"
	CodeUnavailable        = "unavailable"

	// Invite codes. Invites also use unknown_target, room_full, room_ended,
	// room_not_found, not_available, and unavailable.
	CodeNoActiveRoom      = "no_active_room"
	CodeTargetInRoom      = "target_in_room"
	CodeAlreadyInSameRoom = "already_in_same_room"
	CodeAlreadyInRoom     = "already_in_room"
	CodeInviteCooldown    = "invite_cooldown"
	CodeInviteRateLimited = "invite_rate_limited"
	CodeInviteExpired     = "invite_expired"

	// CodeCannotInviteBot refuses a room invite aimed at an AI companion.
	CodeCannotInviteBot = "cannot_invite_bot"
)

// Channels. "room" is an 8-person invite room. With no RoomGate the hub
// still answers channel "room" with not_available.
const (
	ChannelLobby = "lobby"
	ChannelRoom  = "room"
)

// Person is the only public shape for someone in a hall.
// id is a random session id, not a user id.
type Person struct {
	ID        string `json:"id"`
	Nickname  string `json:"nickname"`
	Outfit    string `json:"outfit"`
	Hair      string `json:"hair"`
	Accessory string `json:"accessory"`
	// Bubble is a chat colour art id. Empty is omitted and means the default.
	Bubble string `json:"bubble,omitempty"`
	// Gender is "male" when a player picked Nam. Empty means the drawn female
	// art. AI companions always send "male" or "female".
	Gender string  `json:"gender,omitempty"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Facing string  `json:"facing"`
	Action string  `json:"action"`
	// IsBot, Kind ("ai"), and Persona are set on AI companions only.
	IsBot   bool   `json:"is_bot,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Persona string `json:"persona,omitempty"`
	// HasCaroCrown is set for the rest of the Vietnam day after the account's
	// first Caro Boss win. AI companions never have it.
	HasCaroCrown bool `json:"has_caro_crown,omitempty"`
	// CaroWeeklyRank is 1, 2, or 3 while the account holds that place on this
	// Vietnam week's Caro board. CaroWinStreak is set from 3 wins in a row.
	// AI companions never have either.
	CaroWeeklyRank int `json:"caro_weekly_rank,omitempty"`
	CaroWinStreak  int `json:"caro_win_streak,omitempty"`
}

// Count is one Sảnh occupancy line, e.g. label "Sảnh 1 · 12/28".
type Count struct {
	Lobby     int    `json:"lobby"`
	Count     int    `json:"count"`
	Cap       int    `json:"cap"`
	Label     string `json:"label"`
	HasFriend bool   `json:"has_friend"`
}

// Rooms describes invite rooms on a lobby hello.
// Status is "available" once a RoomGate is set, and "not_available" until then.
type Rooms struct {
	Status     string `json:"status"`
	Size       int    `json:"size"`
	CodeLength int    `json:"code_length"`
	InviteURL  string `json:"invite_url"`
}

// Event is one thing that happened since the previous tick.
// join and leave use id. wave, heart, cheer, poke, and compliment use from
// and target. message is a server-chosen sentence: the nudge text, or an AI
// companion's speech bubble. Presence frames still omit email, photo, level,
// and points.
type Event struct {
	Op      string `json:"op"`
	ID      string `json:"id,omitempty"`
	From    string `json:"from,omitempty"`
	Target  string `json:"target,omitempty"`
	Message string `json:"message,omitempty"`
	// Tree is set on tree_watered and tree_level_up. Those are server events
	// queued onto the next room tick. They do not spend MessagesPerSec.
	Tree *TreeEvent `json:"tree,omitempty"`
}

// TreeEvent is the shared-tree payload on a room tick.
// Name is a display name. There is no account id.
type TreeEvent struct {
	Name     string  `json:"name,omitempty"`
	Waters   int     `json:"waters"`
	Required int     `json:"required"`
	Progress float64 `json:"progress"`
	Stage    int     `json:"stage"`
	TreeType string  `json:"tree_type"`
}

// PublicGender keeps only the male placeholder. Anything else stays empty
// so older clients and the female art do not grow a new JSON field.
func PublicGender(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), "male") {
		return "male"
	}
	return ""
}

func roomInfo() Rooms {
	return Rooms{
		Status:     "not_available",
		Size:       RoomCap,
		CodeLength: RoomCodeLen,
		InviteURL:  RoomInviteURL,
	}
}

// LobbyLabel formats the switcher line. The dot is U+00B7.
func LobbyLabel(lobby, count, cap int) string {
	return fmt.Sprintf("Sảnh %d · %d/%d", lobby, count, cap)
}
