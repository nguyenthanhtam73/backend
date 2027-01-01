package dto

// OnboardingSkinIssue is one row on the onboarding result issue list (from vision pass).
type OnboardingSkinIssue struct {
	ID    string   `json:"id"`    // acne | dark_spots | large_pores | dryness | redness | oily | uneven_tone | texture | fine_lines
	Level string   `json:"level"` // mild | moderate | marked
	Zones []string `json:"zones"` // forehead | nose | cheeks | chin | jaw | perioral | temples | t_zone — only if named for this issue; always []
	Why   string   `json:"why"`
	Use   []string `json:"use"`   // product types only, max 2; always []
	Avoid []string `json:"avoid"` // max 2; always []
	// Kind applies to dark_spots only (from vision JSON): post_acne_marks | sun_spots | freckles | melasma_like.
	Kind string `json:"kind,omitempty"`
	// Label is the user-facing pigment name when Kind is set (vi/en).
	Label string `json:"label,omitempty"`
	// AutoFilled is true when the server added this tile from vision signals (omitted from JSON).
	AutoFilled bool `json:"-"`
}
