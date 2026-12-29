package repository

import (
	"context"
	"fmt"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/traffic"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// DefaultTrafficRowsPerDay bounds how many distinct counters one day can hold
// before new content slugs are folded into traffic.OtherPath.
const DefaultTrafficRowsPerDay = 5000

// TrafficRepository persists signup attribution and daily traffic counters.
type TrafficRepository struct {
	db         *gorm.DB
	rowsPerDay int64
}

// NewTrafficRepository returns a repository backed by GORM.
func NewTrafficRepository(db *gorm.DB) *TrafficRepository {
	return &TrafficRepository{db: db, rowsPerDay: DefaultTrafficRowsPerDay}
}

// SetRowsPerDayForTest replaces the daily row cap.
func (r *TrafficRepository) SetRowsPerDayForTest(n int64) { r.rowsPerDay = n }

// CreateSignupAttribution stores the first touch of one account. An existing
// row is kept.
func (r *TrafficRepository) CreateSignupAttribution(ctx context.Context, row *domain.SignupAttribution) error {
	if r == nil || r.db == nil {
		return fmt.Errorf("database not configured")
	}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(row).Error
}

// SignupAttribution returns the account's first touch, or (nil, nil).
func (r *TrafficRepository) SignupAttribution(ctx context.Context, userID uuid.UUID) (*domain.SignupAttribution, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("database not configured")
	}
	var rows []domain.SignupAttribution
	if err := r.db.WithContext(ctx).Where("user_id = ?", userID).Limit(1).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// Increment adds one to the counter identified by row. landingSlug and
// pageSlug mark open-ended paths that may be folded when the day is full.
func (r *TrafficRepository) Increment(ctx context.Context, row domain.TrafficDailyCount, landingSlug, pageSlug bool) error {
	if r == nil || r.db == nil {
		return fmt.Errorf("database not configured")
	}
	db := r.db.WithContext(ctx)
	res := db.Model(&domain.TrafficDailyCount{}).
		Where("day = ? AND event = ? AND source_group = ? AND landing_path = ? AND page_path = ? AND ingredient_pair = ? AND tier = ?",
			row.Day, row.Event, row.SourceGroup, row.LandingPath, row.PagePath, row.IngredientPair, row.Tier).
		UpdateColumn("hits", gorm.Expr("hits + 1"))
	if res.Error != nil || res.RowsAffected > 0 {
		return res.Error
	}

	if landingSlug || pageSlug {
		var rows int64
		if err := db.Model(&domain.TrafficDailyCount{}).Where("day = ?", row.Day).Count(&rows).Error; err != nil {
			return err
		}
		if rows >= r.rowsPerDay {
			if landingSlug {
				row.LandingPath = traffic.OtherPath
			}
			if pageSlug {
				row.PagePath = traffic.OtherPath
			}
		}
	}

	row.Hits = 1
	return db.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "day"}, {Name: "event"}, {Name: "source_group"}, {Name: "landing_path"},
			{Name: "page_path"}, {Name: "ingredient_pair"}, {Name: "tier"},
		},
		DoUpdates: clause.Assignments(map[string]any{"hits": gorm.Expr("traffic_daily_counts.hits + 1")}),
	}).Create(&row).Error
}
