package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/traffic"
)

// signupSourceSQL is the source group of one account, for a query that has
// users u LEFT JOIN signup_attributions a. Without attribution, an account
// whose first session (the one registration opens) is an app session is
// "android".
const signupSourceSQL = `CASE
        WHEN a.user_id IS NOT NULL THEN a.source_group
        WHEN (SELECT s.client_kind FROM refresh_sessions s WHERE s.user_id = u.id
              ORDER BY s.created_at, s.id LIMIT 1) = '` + domain.RefreshClientAndroid + `' THEN '` + traffic.SourceAndroid + `'
        ELSE '` + traffic.SourceUnknown + `'
    END`

// TrafficEventTotal is the sum of one event, source and tier.
type TrafficEventTotal struct {
	Event       string
	SourceGroup string
	Tier        string
	Hits        int64
}

// TrafficPathTotal is the visits of one landing page.
type TrafficPathTotal struct {
	LandingPath string
	Hits        int64
}

// TrafficPairTotal is the tool uses of one ingredient pair and tier.
type TrafficPairTotal struct {
	IngredientPair string
	Tier           string
	Hits           int64
}

// SignupTotal is the signups of one source and landing page.
type SignupTotal struct {
	SourceGroup string
	LandingPath string
	Signups     int64
}

// TrafficAggregates is the raw material of the traffic report.
type TrafficAggregates struct {
	Events  []TrafficEventTotal
	Visits  []TrafficPathTotal
	Pairs   []TrafficPairTotal
	Signups []SignupTotal
}

// Aggregates reads the counters for the civil days fromDay..toDay (UTC midnight,
// as stored) and the accounts created in [start, end), leaving out @example.com.
// It only reads.
func (r *TrafficRepository) Aggregates(ctx context.Context, fromDay, toDay, start, end time.Time) (TrafficAggregates, error) {
	var out TrafficAggregates
	if r == nil || r.db == nil {
		return out, fmt.Errorf("database not configured")
	}
	db := r.db.WithContext(ctx)

	if err := db.Raw(`
SELECT event, source_group, tier, SUM(hits) AS hits
FROM traffic_daily_counts
WHERE day >= ? AND day <= ?
GROUP BY event, source_group, tier`, fromDay, toDay).Scan(&out.Events).Error; err != nil {
		return out, fmt.Errorf("traffic event totals: %w", err)
	}

	if err := db.Raw(`
SELECT landing_path, SUM(hits) AS hits
FROM traffic_daily_counts
WHERE day >= ? AND day <= ? AND event = ?
GROUP BY landing_path`, fromDay, toDay, traffic.EventVisit).Scan(&out.Visits).Error; err != nil {
		return out, fmt.Errorf("traffic landing totals: %w", err)
	}

	if err := db.Raw(`
SELECT ingredient_pair, tier, SUM(hits) AS hits
FROM traffic_daily_counts
WHERE day >= ? AND day <= ? AND event = ? AND ingredient_pair <> ''
GROUP BY ingredient_pair, tier`, fromDay, toDay, traffic.EventToolUse).Scan(&out.Pairs).Error; err != nil {
		return out, fmt.Errorf("traffic pair totals: %w", err)
	}

	if err := db.Raw(`
SELECT source_group, landing_path, COUNT(*) AS signups
FROM (
    SELECT `+signupSourceSQL+` AS source_group,
           COALESCE(a.landing_path, '') AS landing_path
    FROM users u
    LEFT JOIN signup_attributions a ON a.user_id = u.id
    WHERE u.created_at >= ? AND u.created_at < ? AND LOWER(u.email) NOT LIKE ?
) AS signups
GROUP BY source_group, landing_path`, start.UTC(), end.UTC(), "%@example.com").Scan(&out.Signups).Error; err != nil {
		return out, fmt.Errorf("traffic signup totals: %w", err)
	}
	return out, nil
}
