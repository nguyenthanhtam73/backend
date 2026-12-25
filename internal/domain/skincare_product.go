package domain

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Accepted SkincareProduct.UsageTime values. Empty means not set.
const (
	UsageTimeMorning = "morning"
	UsageTimeEvening = "evening"
	UsageTimeBoth    = "both"
)

// Limits for the optional shelf-life and usage fields.
const (
	MinPAOMonths     = 1
	MaxPAOMonths     = 60
	MaxUsageTipRunes = 500
)

// SkincareProduct is an item in the user's skincare wardrobe (cabinet).
type SkincareProduct struct {
	ID     uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	UserID uuid.UUID `gorm:"type:uuid;not null;index" json:"user_id"`

	Name     string `gorm:"size:200;not null" json:"name"`
	Brand    string `gorm:"size:120" json:"brand,omitempty"`
	Category string `gorm:"size:64" json:"category,omitempty"` // cleanser, serum, SPF, etc.
	Notes    string `gorm:"type:text" json:"notes,omitempty"`

	OpenedAt *time.Time `json:"opened_at,omitempty"`

	// PAOMonths is the period after opening, in months.
	PAOMonths *int `gorm:"column:pao_months;type:integer" json:"pao_months,omitempty"`
	// ExpiresAt is the expiry date printed on the package.
	ExpiresAt *time.Time `gorm:"type:date" json:"expires_at,omitempty"`
	UsageTime string     `gorm:"size:16" json:"usage_time,omitempty"`
	UsageTip  string     `gorm:"type:text" json:"usage_tip,omitempty"`

	// Insight is the cabinet card (plain Vietnamese). Written by POST .../insight.
	Insight   json.RawMessage `gorm:"column:insight;type:jsonb" json:"insight,omitempty"`
	InsightAt *time.Time      `gorm:"column:insight_at" json:"insight_at,omitempty"`

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`

	User User `gorm:"foreignKey:UserID" json:"-"`
}

func (SkincareProduct) TableName() string {
	return "skincare_products"
}

func (p *SkincareProduct) BeforeCreate(tx *gorm.DB) error {
	if p.ID == uuid.Nil {
		p.ID = uuid.New()
	}
	return nil
}
