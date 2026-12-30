package domain

import (
	"time"

	"github.com/google/uuid"
)

// AuthHandoffToken is the one outstanding browser handoff of an account. The
// raw token is never stored. UserID is the primary key, so a new mint replaces
// the previous one.
type AuthHandoffToken struct {
	UserID    uuid.UUID `gorm:"column:user_id;type:uuid;primaryKey"`
	TokenHash string    `gorm:"column:token_hash;size:64;not null;uniqueIndex:idx_auth_handoff_tokens_token_hash"`
	// CredentialHash is the SHA-256 of the password hash at mint time, so a
	// password change voids the token.
	CredentialHash string `gorm:"column:credential_hash;size:64;not null"`
	// NetworkHash is an HMAC of the minting address. It only drives a warning.
	NetworkHash string    `gorm:"column:network_hash;size:64;not null;default:''"`
	ReturnPath  string    `gorm:"column:return_path;size:512;not null;default:''"`
	ExpiresAt   time.Time `gorm:"column:expires_at;not null"`
	CreatedAt   time.Time `gorm:"column:created_at;not null"`
}

// TableName is the auth_handoff_tokens table.
func (AuthHandoffToken) TableName() string { return "auth_handoff_tokens" }
