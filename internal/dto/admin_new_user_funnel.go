package dto

import "time"

// AdminNewUserFunnelResponse is GET /api/v1/admin/stats/new-user-funnel.
type AdminNewUserFunnelResponse struct {
	Days      int       `json:"days"`
	Timezone  string    `json:"timezone"`
	AsOf      time.Time `json:"as_of"`
	Cohort    int       `json:"cohort"`
	Excluded  AdminNewUserFunnelExcluded `json:"excluded"`
	// OnboardingSkipped is users in the cohort who chose “enter app” without finishing onboarding.
	OnboardingSkipped int `json:"onboarding_skipped"`
	// MaturedForSecond is cohort users whose signup was more than 2 civil days ago (denominator note for step 4).
	MaturedForSecond int                      `json:"matured_for_second"`
	Steps            []AdminNewUserFunnelStep `json:"steps"`
	BySource         []AdminNewUserFunnelBySource `json:"by_source"`
}

// AdminNewUserFunnelExcluded counts left out of the cohort (not deleted).
type AdminNewUserFunnelExcluded struct {
	Test  int `json:"test"`
	Staff int `json:"staff"`
}

// AdminNewUserFunnelStep is one funnel step with count and retention from the prior step.
type AdminNewUserFunnelStep struct {
	Key             string   `json:"key"`
	LabelVI         string   `json:"label_vi"`
	Count           int      `json:"count"`
	PctFromPrevious *float64 `json:"pct_from_previous,omitempty"`
}

// AdminNewUserFunnelBySource repeats the four steps for one attribution bucket.
type AdminNewUserFunnelBySource struct {
	Source string                   `json:"source"`
	Steps  []AdminNewUserFunnelStep `json:"steps"`
}