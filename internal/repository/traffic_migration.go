package repository

import (
	"github.com/dadiary/backend/internal/domain"
	"gorm.io/gorm"
)

// applySEOTraffic creates signup_attributions and traffic_daily_counts.
// Postgres runs migrations/056 as written; other databases (SQLite tests)
// build the same tables from the models.
func applySEOTraffic(db *gorm.DB) error {
	if db == nil || db.Dialector == nil {
		return nil
	}
	if db.Dialector.Name() != "postgres" {
		return db.AutoMigrate(&domain.SignupAttribution{}, &domain.TrafficDailyCount{})
	}
	return db.Exec(seoTrafficSQL).Error
}

// seoTrafficSQL is migrations/056_seo_traffic.up.sql.
// TestSEOTrafficMigrationMatchesBoot keeps the two copies the same.
const seoTrafficSQL = `-- SEO visitor measurement. Two new tables, no change to existing ones.
--
-- cmd/api runs this file at boot: repository.AutoMigrate executes the same
-- text on Postgres (see applySEOTraffic). Safe to run again.
--
-- signup_attributions holds the first-touch source of one account. There is no
-- foreign key to users, so creating it takes no lock there. Account deletion
-- removes the row.
--
-- traffic_daily_counts holds anonymous totals per Vietnam civil day. It has no
-- user id, session id, IP address or User-Agent.

CREATE TABLE IF NOT EXISTS signup_attributions (
    user_id UUID NOT NULL,
    source_group VARCHAR(16) NOT NULL,
    referrer_domain VARCHAR(253) NOT NULL DEFAULT '',
    landing_path VARCHAR(200) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id)
);

CREATE TABLE IF NOT EXISTS traffic_daily_counts (
    day DATE NOT NULL,
    event VARCHAR(24) NOT NULL,
    source_group VARCHAR(16) NOT NULL,
    landing_path VARCHAR(200) NOT NULL DEFAULT '',
    page_path VARCHAR(200) NOT NULL DEFAULT '',
    ingredient_pair VARCHAR(40) NOT NULL DEFAULT '',
    tier VARCHAR(8) NOT NULL DEFAULT '',
    hits BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (day, event, source_group, landing_path, page_path, ingredient_pair, tier)
);
`
