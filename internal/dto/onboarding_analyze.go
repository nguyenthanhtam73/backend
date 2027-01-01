package dto

// OnboardingSkinObservations holds structured vision cues from the onboarding photo pass.
type OnboardingSkinObservations struct {
	OverallSkinType string `json:"overall_skin_type"`
	TZone           string `json:"t_zone"`
	Cheeks          string `json:"cheeks"`
	PoreSize        string `json:"pore_size"`
	Texture         string `json:"texture"`
	Redness         string `json:"redness"`
	Pigmentation    string `json:"pigmentation"`
	AcneStatus      string `json:"acne_status"`
	OilinessLevel   string `json:"oiliness_level"`
}

// OnboardingSkinAnalyzeResponse is returned by POST /onboarding/analyze-skin (AI vision + structured guesses).
// All guesses are non-diagnostic — users must confirm or edit before persisting profile.
type OnboardingSkinAnalyzeResponse struct {
	SkinTypeGuess      string   `json:"skin_type_guess"`     // dry|oily|combo|normal|sensitive|prefer_not
	UndertoneGuess     string   `json:"undertone_guess"`     // cool|warm|neutral|deep|fair|prefer_not
	Concerns           []string `json:"concerns"`            // stable ids (includes oily), see onboarding concern vocabulary
	SuggestedGoal      string   `json:"suggested_goal"`      // glow|clear_acne|barrier|anti_aging|unsure (PIH still maps to glow until web ships even_tone)
	BarrierSignal      string   `json:"barrier_signal"`      // possibly_compromised|likely_ok|unclear
	Confidence         float64  `json:"confidence"`          // 0–1 model self-rated
	VisualObservations []string `json:"visual_observations"` // derived bullets for coach + UI
	CoachingNotes      string   `json:"coaching_notes"`      // coach pass: structured buddy readback + tips
	NonDiagnostic      string   `json:"non_diagnostic"`      // mandatory disclaimer line
	PhotoQuality       struct {
		Sufficient        bool                          `json:"sufficient"`
		Tips              []string                      `json:"tips"`
		LimitedReason     string                        `json:"limited_reason,omitempty"` // e.g. makeup_filter for retake copy
		Checks            *OnboardingPhotoQualityChecks `json:"checks,omitempty"`
		ModelPhotoQuality string                        `json:"-"` // vision photo_quality: good|average|poor (server-only)
	} `json:"photo_quality"`
	SkinObservations     *OnboardingSkinObservations `json:"skin_observations,omitempty"`
	DetailedObservations string                      `json:"detailed_observations,omitempty"`
	MainConcerns         []string                    `json:"main_concerns,omitempty"` // raw labels from vision (often Vietnamese)
	SkinTone             string                      `json:"skin_tone,omitempty"`
	ModelUsed            string                      `json:"model_used"` // vision model id for transparency

	// Structured photo readback (vision + server normalize).
	SeverityLevel  string   `json:"severity_level"`  // mild|moderate|dense
	PrimaryRegions []string `json:"primary_regions"` // cheeks|t_zone|perioral|forehead|chin|jaw|nose|…
	ConcernTypes   []string `json:"concern_types"`   // inflammatory_acne|comedones|pih|redness_irritation|…
	Phase          string   `json:"phase"`           // calm_first|can_add_active
	Summary        string   `json:"summary"`         // photo-specific; must not downplay dense flares

	// Issues is the per-issue result list for the new onboarding UI (max 6, most important first).
	Issues []OnboardingSkinIssue `json:"issues"`

	// Morphology verdict from the Go classifier (see service/ai/morphology_classify.go).
	// MorphologyGroup is the group care advice must follow; NeedsMoreInfo means the photo
	// alone cannot separate look-alikes (e.g. milia vs closed comedones) and the user
	// should answer ClarifyQuestions instead of receiving a confident wrong group.
	MorphologyGroup  string   `json:"morphology_group,omitempty"`
	GroupConfidence  string   `json:"group_confidence,omitempty"` // high|medium|low
	NeedsMoreInfo    bool     `json:"needs_more_info,omitempty"`
	ClarifyQuestions []string `json:"clarify_questions,omitempty"`

	// Product guidance (generic always; affiliate fields only when catalog matches).
	ProductGuidance    []ProductGuidanceItem `json:"product_guidance,omitempty"`
	ProductSuggestions []ProductSuggestion   `json:"product_suggestions,omitempty"`
}
