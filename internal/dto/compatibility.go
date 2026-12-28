package dto

// CompatibilityQuota is the caller's rolling-window quota.
type CompatibilityQuota struct {
	Tier        string `json:"tier"` // free | premium | admin
	Limit       int    `json:"limit"`
	Used        int    `json:"used"`
	Remaining   int    `json:"remaining"`
	WindowHours int    `json:"window_hours"`
	// NextAvailableAt is RFC3339 when Remaining is 0, otherwise null.
	NextAvailableAt *string `json:"next_available_at"`
}

// CompatibilityCheckRequest is the JSON body of POST /tools/check-compatibility.
// Multipart requests use the same field names, with the images as files.
type CompatibilityCheckRequest struct {
	Item1Text  string `json:"item1_text"`
	Item2Text  string `json:"item2_text"`
	Item1Image string `json:"item1_image"` // data:image/...;base64,...
	Item2Image string `json:"item2_image"`
}

// CompatibilityActives lists the actives the model recognised per product.
type CompatibilityActives struct {
	Item1 []string `json:"item1"`
	Item2 []string `json:"item2"`
}

// CompatibilityOrderStep is one block of the suggested layering order.
type CompatibilityOrderStep struct {
	Label string   `json:"label"`
	Steps []string `json:"steps"`
}

// CompatibilityAnalysis is the sanitized model result.
type CompatibilityAnalysis struct {
	IsValidCosmetics   bool                     `json:"is_valid_cosmetics"`
	Item1Name          string                   `json:"item1_name"`
	Item2Name          string                   `json:"item2_name"`
	DetectedActives    CompatibilityActives     `json:"detected_actives"`
	Verdict            string                   `json:"verdict"` // ok | am_pm | alternate | avoid
	Headline           string                   `json:"headline"`
	Why                string                   `json:"why"`
	OrderSteps         []CompatibilityOrderStep `json:"order_steps"`
	WhoShouldAvoid     []string                 `json:"who_should_avoid"`
	VietnamWeatherNote string                   `json:"vietnam_weather_note"`
	IrritationTips     []string                 `json:"irritation_tips"`
}

// CompatibilityCheckResponse answers a check of two cosmetic products.
type CompatibilityCheckResponse struct {
	CompatibilityAnalysis
	Quota CompatibilityQuota `json:"quota"`
}

// CompatibilityRefusedResponse answers input that is not two cosmetic products.
type CompatibilityRefusedResponse struct {
	IsValidCosmetics bool               `json:"is_valid_cosmetics"`
	Message          string             `json:"message"`
	Quota            CompatibilityQuota `json:"quota"`
}
