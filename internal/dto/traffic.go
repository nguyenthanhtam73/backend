package dto

// TrafficEventRequest is the POST /api/v1/analytics/events body. It carries no
// visitor, session or account identifier.
type TrafficEventRequest struct {
	Event       string `json:"event"`
	LandingPath string `json:"landing_path"`
	// Referrer is document.referrer or its hostname. Only the hostname is used.
	Referrer string `json:"referrer"`
	// Path is the page the event happened on (guide_view, signup_cta_click).
	Path        string `json:"path"`
	IngredientA string `json:"ingredient_a"`
	IngredientB string `json:"ingredient_b"`
}
