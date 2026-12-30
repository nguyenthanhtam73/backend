package dto

import "time"

// AdminTrafficStats is GET /api/v1/admin/traffic-stats. Counts only.
type AdminTrafficStats struct {
	Days int `json:"days"`
	// From and To are Vietnam civil days (YYYY-MM-DD), both included.
	From               string               `json:"from"`
	To                 string               `json:"to"`
	Timezone           string               `json:"timezone"`
	Totals             AdminTrafficTotals   `json:"totals"`
	BySource           []AdminTrafficSource `json:"by_source"`
	TopLandingPages    []AdminTrafficPage   `json:"top_landing_pages"`
	TopIngredientPairs []AdminTrafficPair   `json:"top_ingredient_pairs"`
	AsOf               time.Time            `json:"as_of"`
}

// AdminTrafficTotals sums the whole range.
type AdminTrafficTotals struct {
	Visits          int64 `json:"visits"`
	Signups         int64 `json:"signups"`
	GuideViews      int64 `json:"guide_views"`
	ToolUsesFree    int64 `json:"tool_uses_free"`
	ToolUsesAI      int64 `json:"tool_uses_ai"`
	SignupCTAClicks int64 `json:"signup_cta_clicks"`
	// Sessions moved from an in-app browser to another browser.
	HandoffsCreated   int64 `json:"handoffs_created"`
	HandoffsCompleted int64 `json:"handoffs_completed"`
}

// AdminTrafficSource is one traffic source group.
type AdminTrafficSource struct {
	SourceGroup string `json:"source_group"`
	Visits      int64  `json:"visits"`
	Signups     int64  `json:"signups"`
}

// AdminTrafficPage is one landing page.
type AdminTrafficPage struct {
	LandingPath string `json:"landing_path"`
	Visits      int64  `json:"visits"`
	Signups     int64  `json:"signups"`
}

// AdminTrafficPair is one looked-up ingredient pair.
type AdminTrafficPair struct {
	IngredientA string `json:"ingredient_a"`
	IngredientB string `json:"ingredient_b"`
	Free        int64  `json:"free"`
	AI          int64  `json:"ai"`
	Total       int64  `json:"total"`
}
