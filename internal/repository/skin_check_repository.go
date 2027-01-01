package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
	"github.com/dadiary/backend/internal/reminder"
	"github.com/dadiary/backend/internal/streaktime"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SkinCheckWriter creates skin checks and related AI analysis rows.
type SkinCheckWriter interface {
	CreateWithAnalysis(ctx context.Context, check *domain.SkinCheck, analysis *domain.SkinAnalysis) error
}

// SkinCheckReader loads checks for handlers and background jobs.
type SkinCheckReader interface {
	GetByIDForOwner(ctx context.Context, id uuid.UUID, ownerID uuid.UUID) (*domain.SkinCheck, error)
	GetByID(ctx context.Context, id uuid.UUID) (*domain.SkinCheck, error)
}

// SkinAnalysisSaver persists analysis updates from the AI worker.
type SkinAnalysisSaver interface {
	SaveAnalysis(ctx context.Context, a *domain.SkinAnalysis) error
}

// GormSkinCheckRepository implements skin check persistence.
type GormSkinCheckRepository struct {
	db *gorm.DB
}

// NewSkinCheckRepository returns a repository backed by GORM.
func NewSkinCheckRepository(db *gorm.DB) *GormSkinCheckRepository {
	return &GormSkinCheckRepository{db: db}
}

func (r *GormSkinCheckRepository) dbOrErr() (*gorm.DB, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("database not configured")
	}
	return r.db, nil
}

// CreateWithAnalysis persists skin check and pending analysis atomically.
//
// When ctx already carries a transaction (see repository.WithTx), work joins
// that transaction so callers can commit SkinCheck + Streak together. Otherwise
// a dedicated transaction is opened for just this write.
func (r *GormSkinCheckRepository) CreateWithAnalysis(ctx context.Context, check *domain.SkinCheck, analysis *domain.SkinAnalysis) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	run := func(tx *gorm.DB) error {
		if err := tx.Create(check).Error; err != nil {
			return err
		}
		analysis.SkinCheckID = check.ID
		if err := tx.Create(analysis).Error; err != nil {
			return err
		}
		return nil
	}
	if existing := TxFromContext(ctx); existing != nil {
		return run(existing)
	}
	return db.WithContext(ctx).Transaction(run)
}

// GetByIDForOwner returns a check with analysis if owned by ownerID.
func (r *GormSkinCheckRepository) GetByIDForOwner(ctx context.Context, id uuid.UUID, ownerID uuid.UUID) (*domain.SkinCheck, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	var s domain.SkinCheck
	tx := db.WithContext(ctx).Preload("Analysis").Where("id = ? AND user_id = ?", id, ownerID).First(&s)
	if tx.Error != nil {
		if errors.Is(tx.Error, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, tx.Error
	}
	return &s, nil
}

// ListRecentForCoach returns recent check-ins for the AI coach (minimal columns, excludes excludeID).
// Used to personalize tone and spot trends without re-loading full photo URLs.
func (r *GormSkinCheckRepository) ListRecentForCoach(ctx context.Context, userID uuid.UUID, excludeID uuid.UUID, limit int) ([]domain.SkinCheck, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 10 {
		limit = 5
	}
	q := db.WithContext(ctx).
		Select("id", "check_date", "conditions", "symptoms", "title", "user_note", "created_at").
		Where("user_id = ?", userID).
		Order("created_at DESC").
		Limit(limit)
	if excludeID != uuid.Nil {
		q = q.Where("id <> ?", excludeID)
	}
	var rows []domain.SkinCheck
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListRecentWithAnalysis returns recent check-ins WITH their AI analysis row
// preloaded so the user-memory builder can show "previous AI line" hints to
// the coach. Compared to ListRecentForCoach this loads a few more columns
// (image URLs for photo count, all summary fields on Analysis) so the model
// can see what it told the user last time.
//
// limit is bounded to [1, 10]; pass 0 for the default (6).
func (r *GormSkinCheckRepository) ListRecentWithAnalysis(ctx context.Context, userID uuid.UUID, excludeID uuid.UUID, limit int) ([]domain.SkinCheck, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 6
	}
	if limit > 10 {
		limit = 10
	}
	q := db.WithContext(ctx).
		Preload("Analysis").
		Select("id", "user_id", "check_date", "conditions", "symptoms", "title", "user_note", "image_urls", "created_at").
		Where("user_id = ?", userID).
		Order("check_date DESC, created_at DESC").
		Limit(limit)
	if excludeID != uuid.Nil {
		q = q.Where("id <> ?", excludeID)
	}
	var rows []domain.SkinCheck
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// GetByID loads a check by primary key with Analysis preloaded.
func (r *GormSkinCheckRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.SkinCheck, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	var s domain.SkinCheck
	tx := db.WithContext(ctx).Preload("Analysis").Where("id = ?", id).First(&s)
	if tx.Error != nil {
		if errors.Is(tx.Error, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, tx.Error
	}
	return &s, nil
}

// CountForUser returns the total number of skin checks the user has
// recorded (not soft-deleted). Used by the user-memory builder to decide
// whether to emit a monthly digest of older history.
func (r *GormSkinCheckRepository) CountForUser(ctx context.Context, userID uuid.UUID) (int64, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return 0, err
	}
	conn := DBFromContext(ctx, db)
	var count int64
	if err := conn.
		Model(&domain.SkinCheck{}).
		Where("user_id = ?", userID).
		Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// HasCheckedInToday reports whether the user already has a SkinCheck whose
// check_date equals today's civil day in Asia/Ho_Chi_Minh (see streaktime).
// Uses the composite index on (user_id, check_date).
func (r *GormSkinCheckRepository) HasCheckedInToday(
	ctx context.Context,
	userID uuid.UUID,
) (bool, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return false, err
	}
	if userID == uuid.Nil {
		return false, fmt.Errorf("user id required")
	}

	today := streaktime.Today() // date-only, UTC midnight of VN civil day
	conn := DBFromContext(ctx, db)
	var count int64
	err = conn.
		Model(&domain.SkinCheck{}).
		Where("user_id = ? AND check_date = ?", userID, today).
		Limit(1).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// HasCheckedInBetween reports whether the user has a skin check whose
// created_at falls in [start, end). Callers pass the user's local civil day
// so a reminder can skip someone who already checked in on that local date,
// including when that date is not the Vietnam civil day stored in check_date.
func (r *GormSkinCheckRepository) HasCheckedInBetween(
	ctx context.Context,
	userID uuid.UUID,
	start, end time.Time,
) (bool, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return false, err
	}
	if userID == uuid.Nil {
		return false, fmt.Errorf("user id required")
	}
	if !end.After(start) {
		return false, nil
	}
	conn := DBFromContext(ctx, db)
	var count int64
	err = conn.
		Model(&domain.SkinCheck{}).
		Where("user_id = ? AND created_at >= ? AND created_at < ?", userID, start, end).
		Limit(1).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

const adminActivityListCap = 200

// ListByCheckDate returns every check-in on a Vietnam civil day (UTC-midnight
// date column), newest first, with User preloaded for the admin activity view.
func (r *GormSkinCheckRepository) ListByCheckDate(ctx context.Context, day time.Time) ([]domain.SkinCheck, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	d := streaktime.DateOf(day)
	var rows []domain.SkinCheck
	if err := db.WithContext(ctx).
		Preload("User").
		Where("check_date = ?", d).
		Order("created_at DESC").
		Limit(adminActivityListCap).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListDistinctCheckDates returns unique SkinCheck calendar days (UTC date) for
// a user, ascending. Used by streak reconcile to replay history.
func (r *GormSkinCheckRepository) ListDistinctCheckDates(
	ctx context.Context,
	userID uuid.UUID,
) ([]time.Time, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	conn := DBFromContext(ctx, db)
	var dates []time.Time
	if err := conn.
		Model(&domain.SkinCheck{}).
		Where("user_id = ?", userID).
		Distinct("check_date").
		Order("check_date ASC").
		Pluck("check_date", &dates).Error; err != nil {
		return nil, err
	}
	return dates, nil
}

// LatestCheckDateBefore returns the newest check_date earlier than day, or
// (nil, nil) when there is none.
func (r *GormSkinCheckRepository) LatestCheckDateBefore(ctx context.Context, userID uuid.UUID, day time.Time) (*time.Time, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	var rows []domain.SkinCheck
	err = DBFromContext(ctx, db).
		Select("check_date").
		Where("user_id = ? AND check_date < ?", userID, normalizeDay(day)).
		Order("check_date DESC").
		Limit(1).
		Find(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0].CheckDate, nil
}

// FirstCheckDate returns MIN(check_date) for the user, or (nil, nil) when they
// have never checked in. Used as the "app start" boundary for streak mini-history.
func (r *GormSkinCheckRepository) FirstCheckDate(
	ctx context.Context,
	userID uuid.UUID,
) (*time.Time, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	conn := DBFromContext(ctx, db)
	var first sql.NullTime
	err = conn.
		Model(&domain.SkinCheck{}).
		Select("MIN(check_date)").
		Where("user_id = ?", userID).
		Scan(&first).Error
	if err != nil {
		return nil, err
	}
	if !first.Valid {
		return nil, nil
	}
	t := first.Time.UTC()
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return &day, nil
}

// HasCheckInAfterDay reports whether the user has any check_date strictly after
// day (VN civil midnight UTC encoding).
func (r *GormSkinCheckRepository) HasCheckInAfterDay(
	ctx context.Context,
	userID uuid.UUID,
	day time.Time,
) (bool, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return false, err
	}
	if userID == uuid.Nil {
		return false, fmt.Errorf("user id required")
	}
	d := streaktime.DateOf(day)
	conn := DBFromContext(ctx, db)
	var count int64
	err = conn.
		Model(&domain.SkinCheck{}).
		Where("user_id = ? AND check_date > ?", userID, d).
		Limit(1).
		Count(&count).Error
	return count > 0, err
}

// HasCheckedInOn reports whether the user has a skin check on the Vietnam
// civil day of day (stored as UTC midnight, same as check_date).
func (r *GormSkinCheckRepository) HasCheckedInOn(
	ctx context.Context,
	userID uuid.UUID,
	day time.Time,
) (bool, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return false, err
	}
	if userID == uuid.Nil {
		return false, fmt.Errorf("user id required")
	}
	d := streaktime.DateOf(day)
	conn := DBFromContext(ctx, db)
	var count int64
	err = conn.
		Model(&domain.SkinCheck{}).
		Where("user_id = ? AND check_date = ?", userID, d).
		Limit(1).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// FirstCheckCohort is one user whose earliest check-in falls on FirstCheck.
type FirstCheckCohort struct {
	UserID     uuid.UUID
	FirstCheck time.Time
}

// ListUsersByFirstCheckDates returns users whose MIN(check_date) is one of
// dates (Vietnam civil days, UTC midnight). The 19:30 D1/Day-3 email passes
// reminder.JobEveningEmail. reminder.ExcludeMuted drops reminder_enabled =
// false. reminder.ExcludeScheduled drops a saved schedule; that email is
// sent inside the user's one scheduled moment instead. NULL and
// true-without-time stay in the cohort. The hourly D0 email uses ListDue.
func (r *GormSkinCheckRepository) ListUsersByFirstCheckDates(
	ctx context.Context,
	dates []time.Time,
	limit int,
	job reminder.JobID,
) ([]FirstCheckCohort, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	if len(dates) == 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 5000 {
		limit = 5000
	}
	norm := make([]time.Time, 0, len(dates))
	for _, d := range dates {
		norm = append(norm, streaktime.DateOf(d))
	}
	sqlRows, err := reminder.ExcludeScheduled(reminder.ExcludeMuted(ctx, db.WithContext(ctx).
		Model(&domain.SkinCheck{}).
		Select("CAST(user_id AS TEXT) AS user_id, MIN(check_date) AS first_check"),
		"user_id",
		job,
	), "user_id").Group("user_id").
		Having("MIN(check_date) IN ?", norm).
		Limit(limit).
		Rows()
	if err != nil {
		return nil, err
	}
	defer sqlRows.Close()
	out := make([]FirstCheckCohort, 0)
	for sqlRows.Next() {
		var userRaw string
		var when any
		if err := sqlRows.Scan(&userRaw, &when); err != nil {
			return nil, err
		}
		id, err := uuid.Parse(userRaw)
		if err != nil || id == uuid.Nil {
			continue
		}
		first, err := coerceStoredTime(when)
		if err != nil {
			return nil, err
		}
		if first.IsZero() {
			continue
		}
		out = append(out, FirstCheckCohort{
			UserID:     id,
			FirstCheck: streaktime.DateOf(first),
		})
	}
	if err := sqlRows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func coerceStoredTime(src any) (time.Time, error) {
	switch v := src.(type) {
	case nil:
		return time.Time{}, nil
	case time.Time:
		return v, nil
	case string:
		return parseStoredTime(v)
	case []byte:
		return parseStoredTime(string(v))
	default:
		return time.Time{}, fmt.Errorf("check date %T", src)
	}
}

func parseStoredTime(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02 15:04:05 -0700 MST",
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("parse check date %q", raw)
}

// MonthlyDigestRow is a single bucket in the older-history digest: how many
// checks happened in this month and which tags/symptoms dominated.
type MonthlyDigestRow struct {
	Month       string   // "2025-04"
	CheckCount  int      // number of checks in this month
	TopTags     []string // up to 3 most-frequent conditions
	TopSymptoms []string // up to 3 most-frequent symptoms
}

// ListMonthlyDigest aggregates older check-ins (those NOT among the most
// recent `skipRecent` rows) into per-month buckets ordered newest month first.
//
// Implementation notes:
//   - We load the rows we need (date + conditions + symptoms only) and do
//     the grouping in Go. SQL grouping over JSONB arrays would be possible
//     but would lock us to Postgres-specific operators; in-Go is portable
//     and fast enough at our scale (a few hundred rows at most per user).
//   - `monthsLimit` caps how many month buckets we emit; pass 0 for default 6.
//   - When the user has < skipRecent + 1 rows, an empty slice is returned —
//     the builder upstream then simply omits the section.
func (r *GormSkinCheckRepository) ListMonthlyDigest(
	ctx context.Context,
	userID uuid.UUID,
	skipRecent int,
	monthsLimit int,
) ([]MonthlyDigestRow, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	if skipRecent < 0 {
		skipRecent = 0
	}
	if monthsLimit <= 0 {
		monthsLimit = 6
	}
	if monthsLimit > 24 {
		monthsLimit = 24
	}

	var rows []domain.SkinCheck
	q := db.WithContext(ctx).
		Select("check_date", "conditions", "symptoms").
		Where("user_id = ?", userID).
		Order("check_date DESC, created_at DESC").
		Offset(skipRecent).
		Limit(1000)
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}

	type bucket struct {
		count    int
		tagCount map[string]int
		symCount map[string]int
	}
	buckets := make(map[string]*bucket)
	order := make([]string, 0, monthsLimit+4)

	for _, c := range rows {
		month := c.CheckDate.UTC().Format("2006-01")
		b, ok := buckets[month]
		if !ok {
			b = &bucket{tagCount: map[string]int{}, symCount: map[string]int{}}
			buckets[month] = b
			order = append(order, month)
		}
		b.count++
		tags, _ := dto.DecodeStringSlice(c.Conditions)
		for _, t := range tags {
			t = strings.TrimSpace(t)
			if t == "" {
				continue
			}
			b.tagCount[t]++
		}
		syms, _ := dto.DecodeStringSlice(c.Symptoms)
		for _, s := range syms {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			b.symCount[s]++
		}
	}

	if len(order) > monthsLimit {
		order = order[:monthsLimit]
	}
	out := make([]MonthlyDigestRow, 0, len(order))
	for _, m := range order {
		b := buckets[m]
		out = append(out, MonthlyDigestRow{
			Month:       m,
			CheckCount:  b.count,
			TopTags:     topNKeys(b.tagCount, 3),
			TopSymptoms: topNKeys(b.symCount, 3),
		})
	}
	return out, nil
}

// topNKeys returns the top-N keys of a count map, ordered by descending count
// then by key (alphabetical) for stability across calls.
func topNKeys(m map[string]int, n int) []string {
	if len(m) == 0 || n <= 0 {
		return nil
	}
	type kv struct {
		k string
		v int
	}
	items := make([]kv, 0, len(m))
	for k, v := range m {
		items = append(items, kv{k, v})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].v != items[j].v {
			return items[i].v > items[j].v
		}
		return items[i].k < items[j].k
	})
	if n > len(items) {
		n = len(items)
	}
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, items[i].k)
	}
	return out
}

// ListForOwner returns the user's skin check-ins ordered by check_date DESC (most
// recent first) with the AI analysis preloaded. Used by the Progress Timeline page.
//
//   - If `since` is the zero time, no lower-bound filter is applied (return all history).
//   - `limit` caps the result; pass 0 or a negative number for "no cap" up to a hard 500 ceiling.
//
// We preload Analysis once instead of N+1 queries so the timeline renders fast even
// with hundreds of entries.
func (r *GormSkinCheckRepository) ListForOwner(ctx context.Context, userID uuid.UUID, since time.Time, limit int) ([]domain.SkinCheck, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	q := db.WithContext(ctx).
		Preload("Analysis").
		Where("user_id = ?", userID).
		Order("check_date DESC, created_at DESC").
		Limit(limit)
	if !since.IsZero() {
		q = q.Where("check_date >= ?", since)
	}
	var rows []domain.SkinCheck
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// CountDistinctUsers returns how many distinct users have ≥1 skin_check.
func (r *GormSkinCheckRepository) CountDistinctUsers(ctx context.Context) (int64, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return 0, err
	}
	var n int64
	err = db.WithContext(ctx).Model(&domain.SkinCheck{}).
		Distinct("user_id").
		Count(&n).Error
	return n, err
}

// CountDistinctUsersCreatedSince counts distinct users with a skin_check
// whose created_at is on/after since (rolling activity window).
func (r *GormSkinCheckRepository) CountDistinctUsersCreatedSince(ctx context.Context, since time.Time) (int64, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return 0, err
	}
	var n int64
	err = db.WithContext(ctx).Model(&domain.SkinCheck{}).
		Where("created_at >= ?", since.UTC()).
		Distinct("user_id").
		Count(&n).Error
	return n, err
}

// FunnelCheckDateRow is one (user, check_date) used for D0/D1 proxies.
type FunnelCheckDateRow struct {
	UserID    uuid.UUID
	CheckDate time.Time
}

// ListFunnelCheckDates returns distinct (user_id, check_date) pairs.
func (r *GormSkinCheckRepository) ListFunnelCheckDates(ctx context.Context) ([]FunnelCheckDateRow, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	var rows []FunnelCheckDateRow
	err = db.WithContext(ctx).Model(&domain.SkinCheck{}).
		Select("user_id", "check_date").
		Distinct("user_id", "check_date").
		Find(&rows).Error
	return rows, err
}

// SetClientKind stores the coach-voice client for one skin check.
// kind is normalized to "android" or "web" by the caller.
func (r *GormSkinCheckRepository) SetClientKind(ctx context.Context, id uuid.UUID, kind string) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	if id == uuid.Nil {
		return fmt.Errorf("skin check id required")
	}
	return db.WithContext(ctx).Model(&domain.SkinCheck{}).
		Where("id = ?", id).
		Update("client_kind", kind).Error
}

// ListCreatedBetween returns skin checks with created_at in [start, end], oldest first.
// Analysis and User are preloaded. Soft-deleted checks are omitted. A soft-deleted
// user is not preloaded, so User.ID stays empty and callers can drop the row.
func (r *GormSkinCheckRepository) ListCreatedBetween(ctx context.Context, start, end time.Time) ([]domain.SkinCheck, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	var rows []domain.SkinCheck
	err = db.WithContext(ctx).
		Preload("Analysis").
		Preload("User").
		Where("created_at >= ? AND created_at <= ?", start.UTC(), end.UTC()).
		Order("created_at ASC").
		Find(&rows).Error
	return rows, err
}

// ListCreatedSince returns skin checks created at or after since, oldest first,
// with Analysis preloaded. Soft-deleted rows are omitted.
func (r *GormSkinCheckRepository) ListCreatedSince(ctx context.Context, since time.Time) ([]domain.SkinCheck, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return nil, err
	}
	var rows []domain.SkinCheck
	err = db.WithContext(ctx).
		Preload("Analysis").
		Where("created_at >= ?", since.UTC()).
		Order("created_at ASC").
		Find(&rows).Error
	return rows, err
}

// SaveAnalysis updates an existing analysis row.
func (r *GormSkinCheckRepository) SaveAnalysis(ctx context.Context, a *domain.SkinAnalysis) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	return db.WithContext(ctx).Save(a).Error
}

// ClaimReanalyze atomically marks a completed/failed analysis as processing so
// only one reanalyze job can start. Failed rows may retry the same UTC day;
// completed rows are limited to one claim per UTC day via last_reanalyzed_at.
// Returns true when this caller won the claim.
//
// The model call itself is locked again by ClaimAnalysisRun, which adopts the
// processing + model_version=pending handoff this update leaves behind. A
// replay CLI racing this claim loses that second UPDATE and does not call the provider.
func (r *GormSkinCheckRepository) ClaimReanalyze(ctx context.Context, skinCheckID uuid.UUID, now time.Time) (bool, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return false, err
	}
	if skinCheckID == uuid.Nil {
		return false, fmt.Errorf("skin check id required")
	}
	now = now.UTC()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	res := db.WithContext(ctx).Model(&domain.SkinAnalysis{}).
		Where("skin_check_id = ?", skinCheckID).
		Where("status IN ?", []domain.AnalysisStatus{
			domain.AnalysisStatusCompleted,
			domain.AnalysisStatusFailed,
		}).
		Where("(status = ? OR last_reanalyzed_at IS NULL OR last_reanalyzed_at < ?)",
			domain.AnalysisStatusFailed, dayStart).
		Updates(map[string]any{
			"status":             domain.AnalysisStatusProcessing,
			"error_message":      "",
			"model_version":      "pending",
			"last_reanalyzed_at": now,
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// AnalysisClaimStaleAge is how long a processing row may sit before another
// worker may take it. Matches the analysis job budget so a live run is not stolen.
const AnalysisClaimStaleAge = 4*time.Minute + 30*time.Second

// EnsurePendingAnalysis inserts a pending skin_analyses row when the check has
// none. The unique skin_check_id index makes the insert atomic: a concurrent
// caller that loses the race finds the existing row and does not error.
func (r *GormSkinCheckRepository) EnsurePendingAnalysis(ctx context.Context, skinCheckID uuid.UUID) error {
	db, err := r.dbOrErr()
	if err != nil {
		return err
	}
	if skinCheckID == uuid.Nil {
		return fmt.Errorf("skin check id required")
	}
	row := &domain.SkinAnalysis{
		SkinCheckID:  skinCheckID,
		Status:       domain.AnalysisStatusPending,
		ModelVersion: "pending",
	}
	return db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "skin_check_id"}},
			DoNothing: true,
		}).
		Create(row).Error
}

// ClaimAnalysisRun atomically moves one analysis into processing for the model
// pipeline and returns the claim token stored in model_version. Only one
// caller — replay CLI, API reanalyze, or the create job — gets RowsAffected = 1.
// Result writes must match that token. A processing row can be reclaimed only
// after AnalysisClaimStaleAge, which is longer than the Process budget.
//
// A non-completed check created in the apology window is marked outage_affected
// in the same statement. Later completion does not clear that flag.
func (r *GormSkinCheckRepository) ClaimAnalysisRun(ctx context.Context, skinCheckID uuid.UUID, now time.Time) (token string, won bool, err error) {
	db, err := r.dbOrErr()
	if err != nil {
		return "", false, err
	}
	if skinCheckID == uuid.Nil {
		return "", false, fmt.Errorf("skin check id required")
	}
	now = now.UTC()
	staleBefore := now.Add(-AnalysisClaimStaleAge)
	token = "run:" + uuid.NewString()
	res := db.WithContext(ctx).Exec(`
UPDATE skin_analyses
SET status = ?, error_message = '', model_version = ?, updated_at = ?,
    outage_affected = CASE
        WHEN outage_affected THEN outage_affected
        WHEN EXISTS (
            SELECT 1 FROM skin_checks
            WHERE skin_checks.id = skin_analyses.skin_check_id
              AND skin_checks.deleted_at IS NULL
              AND skin_checks.created_at >= ?
              AND skin_checks.created_at <= ?
        ) THEN ?
        ELSE outage_affected
    END
WHERE skin_check_id = ? AND deleted_at IS NULL AND (
    status IN (?, ?)
    OR (status = ? AND model_version = ?)
    OR (status = ? AND updated_at < ?)
)`,
		domain.AnalysisStatusProcessing,
		token,
		now,
		domain.OutageApologyStart,
		domain.OutageApologyEnd,
		true,
		skinCheckID,
		domain.AnalysisStatusFailed,
		domain.AnalysisStatusPending,
		domain.AnalysisStatusProcessing,
		"pending",
		domain.AnalysisStatusProcessing,
		staleBefore,
	)
	if res.Error != nil {
		return "", false, res.Error
	}
	if res.RowsAffected != 1 {
		return "", false, nil
	}
	return token, true, nil
}

// FinishAnalysisIfClaim writes a completed analysis only while model_version is
// still this claim token. RowsAffected 0 means a newer worker owns the row.
// outage_affected is left untouched.
func (r *GormSkinCheckRepository) FinishAnalysisIfClaim(ctx context.Context, a *domain.SkinAnalysis, token string) (bool, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return false, err
	}
	if a == nil || a.SkinCheckID == uuid.Nil || strings.TrimSpace(token) == "" {
		return false, fmt.Errorf("analysis claim token required")
	}
	now := time.Now().UTC()
	res := db.WithContext(ctx).Exec(`
UPDATE skin_analyses
SET status = ?, model_version = ?, prompt_version = ?,
    skin_scores = ?, strengths = ?, improvements = ?, routine_hints = ?,
    product_suggestions = ?, avoid_or_patch = ?, safety_flags = ?,
    summary_notes = ?, error_message = ?, analyzed_at = ?, updated_at = ?
WHERE skin_check_id = ? AND model_version = ? AND deleted_at IS NULL`,
		a.Status,
		a.ModelVersion,
		a.PromptVersion,
		jsonOrNull(a.SkinScores),
		jsonOrNull(a.Strengths),
		jsonOrNull(a.Improvements),
		jsonOrNull(a.RoutineHints),
		jsonOrNull(a.ProductSuggestions),
		jsonOrNull(a.AvoidOrPatch),
		jsonOrNull(a.SafetyFlags),
		a.SummaryNotes,
		a.ErrorMessage,
		a.AnalyzedAt,
		now,
		a.SkinCheckID,
		token,
	)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// FailStaleAnalysisIfUnchanged marks one polled row failed only if it is still
// the version the poller saw: same claim token (model_version), same status,
// and the same updated_at. It writes status, error_message, and updated_at.
// It does not write model_version or outage_affected, so a replay that already
// re-claimed the row is left alone. RowsAffected 0 means the poller lost.
func (r *GormSkinCheckRepository) FailStaleAnalysisIfUnchanged(ctx context.Context, seen *domain.SkinAnalysis, message string) (bool, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return false, err
	}
	if seen == nil || seen.ID == uuid.Nil {
		return false, fmt.Errorf("analysis id required")
	}
	seenAt := seen.UpdatedAt
	if seenAt.IsZero() {
		seenAt = seen.CreatedAt
	}
	res := db.WithContext(ctx).Exec(`
UPDATE skin_analyses
SET status = ?, error_message = ?, updated_at = ?
WHERE id = ? AND deleted_at IS NULL
  AND status = ?
  AND model_version = ?
  AND updated_at = ?`,
		domain.AnalysisStatusFailed,
		message,
		time.Now().UTC(),
		seen.ID,
		seen.Status,
		seen.ModelVersion,
		seenAt,
	)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// FailAnalysisIfClaim records a failure only while this claim token still owns the row.
func (r *GormSkinCheckRepository) FailAnalysisIfClaim(ctx context.Context, skinCheckID uuid.UUID, token, message string) (bool, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return false, err
	}
	if skinCheckID == uuid.Nil || strings.TrimSpace(token) == "" {
		return false, fmt.Errorf("analysis claim token required")
	}
	res := db.WithContext(ctx).Exec(`
UPDATE skin_analyses
SET status = ?, error_message = ?, updated_at = ?
WHERE skin_check_id = ? AND model_version = ? AND deleted_at IS NULL`,
		domain.AnalysisStatusFailed,
		message,
		time.Now().UTC(),
		skinCheckID,
		token,
	)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func jsonOrNull(raw []byte) []byte {
	if len(raw) == 0 {
		return []byte("null")
	}
	return raw
}

// LatestCompletedCheckID returns one completed skin check for the admin test link.
func (r *GormSkinCheckRepository) LatestCompletedCheckID(ctx context.Context) (uuid.UUID, error) {
	db, err := r.dbOrErr()
	if err != nil {
		return uuid.Nil, err
	}
	var row domain.SkinCheck
	err = db.WithContext(ctx).
		Model(&domain.SkinCheck{}).
		Select("skin_checks.id").
		Joins("JOIN skin_analyses ON skin_analyses.skin_check_id = skin_checks.id AND skin_analyses.deleted_at IS NULL").
		Where("skin_analyses.status = ?", domain.AnalysisStatusCompleted).
		Order("skin_checks.created_at DESC").
		Limit(1).
		Take(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return uuid.Nil, nil
		}
		return uuid.Nil, err
	}
	return row.ID, nil
}
