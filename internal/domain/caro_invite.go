package domain

import (
	"time"

	"github.com/google/uuid"
)

// Caro friend invites: one shareable link for one friendly 0 xu match. The
// guest needs no account.
const (
	// CaroInviteTTL is how long an unused link can be joined.
	CaroInviteTTL = 24 * time.Hour
	// CaroInviteMaxOpen is how many unjoined links one account keeps.
	// Creating another cancels the oldest.
	CaroInviteMaxOpen = 3
	// CaroInviteWaitTimeout is how long a guest can wait for the inviter.
	// After it the guest's next read starts a match against an AI companion,
	// and the inviter can no longer accept.
	CaroInviteWaitTimeout = 60 * time.Second
	// CaroGuestTokenTTL is how long a guest can keep playing.
	CaroGuestTokenTTL = 2 * time.Hour

	// CaroInviteCodeLen base62 characters are about 71 bits.
	CaroInviteCodeLen = 12
	// CaroGuestNameMaxRunes cuts the guest's chosen name.
	CaroGuestNameMaxRunes = 24
	CaroGuestDefaultName  = "Bạn mới"
	// CaroInviteSharePath is the web page of a link, before the code.
	CaroInviteSharePath = "/caro/invite/"
	// CaroGuestOpponentKey names the guest on the inviter's entry.
	CaroGuestOpponentKey = "guest"
)

// Invite statuses. Expired is derived from expires_at and never stored.
const (
	CaroInviteWaiting   = "waiting"
	CaroInviteActive    = "active"
	CaroInviteCompleted = "completed"
	CaroInviteExpired   = "expired"
	CaroInviteCanceled  = "canceled"
)

// CaroStatusWaiting is the match status a guest sees before the inviter
// accepts. No caro_matches row exists yet.
const CaroStatusWaiting = "waiting"

// Join modes a guest can ask for. Auto is the default.
const CaroJoinAuto = "auto"

// Invite refusal codes. They are part of the wire contract.
const (
	CaroCodeInviteNotFound     = "invite_not_found"
	CaroCodeInviteExpired      = "invite_expired"
	CaroCodeInviteCanceled     = "invite_canceled"
	CaroCodeInviteUsed         = "invite_already_used"
	CaroCodeInviteOwn          = "invite_own"
	CaroCodeInviteNotJoined    = "invite_not_joined"
	CaroCodeInviteGuestGone    = "invite_guest_gone"
	CaroCodeWaitingForInviter  = "waiting_for_inviter"
	CaroCodeInvalidJoinMode    = "invalid_mode"
	CaroCodeGuestTokenMismatch = "guest_token_mismatch"
)

func init() {
	for code, message := range map[string]string{
		CaroCodeInviteNotFound:     "Không tìm thấy lời mời này.",
		CaroCodeInviteExpired:      "Lời mời đã hết hạn. Bạn xin link mới nhé.",
		CaroCodeInviteCanceled:     "Lời mời này đã được huỷ.",
		CaroCodeInviteUsed:         "Link này đã có người vào chơi rồi.",
		CaroCodeInviteOwn:          "Đây là link mời của bạn. Gửi cho bạn bè nhé.",
		CaroCodeInviteNotJoined:    "Chưa có ai vào link này.",
		CaroCodeInviteGuestGone:    "Bạn kia đã đánh với Bé Da hoặc rời đi rồi.",
		CaroCodeWaitingForInviter:  "Đang chờ bạn kia vào ván.",
		CaroCodeInvalidJoinMode:    "Kiểu chơi chưa đúng.",
		CaroCodeGuestTokenMismatch: "Phiên chơi khách không thuộc ván này.",
	} {
		caroMessages[code] = message
	}
}

// CaroInvite is one shareable link. MatchID, GuestID, and GuestName are set
// when a guest joins; MatchID keeps its value if the pending match against
// the inviter turns into one against an AI companion.
type CaroInvite struct {
	Code      string    `gorm:"size:16;primaryKey"`
	InviterID uuid.UUID `gorm:"column:inviter_user_id;type:uuid;not null;index:idx_caro_invites_inviter_status,priority:1"`
	// InviterName and the closet ids are what the public preview shows.
	InviterName      string `gorm:"size:96;not null;default:''"`
	InviterOutfit    string `gorm:"size:64;not null;default:''"`
	InviterHair      string `gorm:"size:64;not null;default:''"`
	InviterAccessory string `gorm:"size:64;not null;default:''"`
	InviterGender    string `gorm:"size:16;not null;default:''"`
	// Status is waiting, active, completed, or canceled.
	Status string `gorm:"size:16;not null;index:idx_caro_invites_inviter_status,priority:2"`
	// MatchMode is empty until joined, then CaroModePvP or CaroModeBot.
	MatchMode string    `gorm:"size:8;not null;default:''"`
	MatchID   uuid.UUID `gorm:"type:uuid;not null;index"`
	GuestID   uuid.UUID `gorm:"type:uuid;not null"`
	GuestName string    `gorm:"size:96;not null;default:''"`
	CreatedAt time.Time `gorm:"not null"`
	ExpiresAt time.Time `gorm:"not null"`
	ClaimedAt *time.Time
	// StartedAt is when the board was dealt. Nil while waiting.
	StartedAt *time.Time

	User User `gorm:"foreignKey:InviterID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"-"`
}

func (CaroInvite) TableName() string { return "caro_invites" }

// PublicStatus is the status at now. A link nobody played on before
// expires_at is expired.
func (i CaroInvite) PublicStatus(now time.Time) string {
	unplayed := i.Status == CaroInviteWaiting || (i.Status == CaroInviteActive && i.StartedAt == nil)
	if unplayed && !now.Before(i.ExpiresAt) {
		return CaroInviteExpired
	}
	return i.Status
}

// CaroInviteClaim is one guest taking a link.
type CaroInviteClaim struct {
	Code      string
	GuestID   uuid.UUID
	GuestName string
	MatchID   uuid.UUID
	MatchMode string
}
