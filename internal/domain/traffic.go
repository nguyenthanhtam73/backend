package domain

import (
	"time"

	"github.com/google/uuid"
)

// SignupAttribution is the first-touch traffic source of one account. It lives
// outside users so that a failure to write it cannot fail the signup.
type SignupAttribution struct {
	UserID         uuid.UUID `gorm:"column:user_id;type:uuid;primaryKey"`
	SourceGroup    string    `gorm:"column:source_group;size:16;not null"`
	ReferrerDomain string    `gorm:"column:referrer_domain;size:253;not null;default:''"`
	LandingPath    string    `gorm:"column:landing_path;size:200;not null;default:''"`
	CreatedAt      time.Time `gorm:"column:created_at;not null"`
}

// TableName is the signup_attributions table.
func (SignupAttribution) TableName() string { return "signup_attributions" }

// TrafficDailyCount is an anonymous counter for one Vietnam civil day. It has
// no visitor, session or account identifier.
type TrafficDailyCount struct {
	Day            time.Time `gorm:"column:day;type:date;primaryKey"`
	Event          string    `gorm:"column:event;size:24;primaryKey"`
	SourceGroup    string    `gorm:"column:source_group;size:16;primaryKey"`
	LandingPath    string    `gorm:"column:landing_path;size:200;primaryKey"`
	PagePath       string    `gorm:"column:page_path;size:200;primaryKey"`
	IngredientPair string    `gorm:"column:ingredient_pair;size:40;primaryKey"`
	Tier           string    `gorm:"column:tier;size:8;primaryKey"`
	Hits           int64     `gorm:"column:hits;not null"`
}

// TableName is the traffic_daily_counts table.
func (TrafficDailyCount) TableName() string { return "traffic_daily_counts" }
