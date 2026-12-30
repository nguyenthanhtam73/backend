package dto

import "time"

// AdminRetentionStats is GET /api/v1/admin/retention-stats. Aggregates only.
type AdminRetentionStats struct {
	Timezone string    `json:"timezone"`
	AsOf     time.Time `json:"as_of"`
	// Today is the current Vietnam civil day. A day-N window counts an account
	// only when signup day + N is before it.
	Today string `json:"today"`
	// Days are the windows, in the order every windows list uses.
	Days     []int                  `json:"days"`
	Notes    AdminRetentionNotes    `json:"notes"`
	Accounts AdminRetentionAccounts `json:"accounts"`
	Overall  []AdminRetentionWindow `json:"overall"`
	BySource []AdminRetentionSource `json:"by_source"`
	// WeeklyCohorts are Monday-to-Sunday signup weeks, newest first.
	WeeklyCohorts []AdminRetentionCohort `json:"weekly_cohorts"`
}

// AdminRetentionNotes states the definitions in words.
type AdminRetentionNotes struct {
	Exact      string `json:"exact"`
	Within     string `json:"within"`
	Activity   string `json:"activity"`
	Exclusions string `json:"exclusions"`
}

// AdminRetentionAccounts says how many accounts the report covers.
type AdminRetentionAccounts struct {
	Included      int `json:"included"`
	ExcludedTest  int `json:"excluded_test"`
	ExcludedStaff int `json:"excluded_staff"`
}

// AdminRetentionWindow is the day-N numbers of one group of accounts.
type AdminRetentionWindow struct {
	Day int `json:"day"`
	// Eligible accounts are old enough for this window. It is the denominator
	// of both rates.
	Eligible int `json:"eligible"`
	// Returned were active on signup day + Day.
	Returned int `json:"returned"`
	// RatePct is 0 to 100 with one decimal, null when Eligible is 0.
	RatePct *float64 `json:"rate_pct"`
	// ReturnedWithin were active on any day from signup day + 1 to + Day.
	ReturnedWithin int      `json:"returned_within"`
	WithinRatePct  *float64 `json:"within_rate_pct"`
	// Complete is true when every account of the group is eligible.
	Complete bool `json:"complete"`
}

// AdminRetentionSource is one signup source group.
type AdminRetentionSource struct {
	SourceGroup string                 `json:"source_group"`
	Accounts    int                    `json:"accounts"`
	Windows     []AdminRetentionWindow `json:"windows"`
}

// AdminRetentionCohort is the accounts that signed up in one week.
type AdminRetentionCohort struct {
	// WeekStart (Monday) and WeekEnd (Sunday) are Vietnam days, YYYY-MM-DD.
	WeekStart string                 `json:"week_start"`
	WeekEnd   string                 `json:"week_end"`
	Accounts  int                    `json:"accounts"`
	Windows   []AdminRetentionWindow `json:"windows"`
}
