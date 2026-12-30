package dto

// HandoffMintRequest is POST /auth/handoff.
type HandoffMintRequest struct {
	// RefreshToken is the caller's current refresh token. An access token alone
	// cannot create a handoff, because the exchange starts a new refresh session.
	RefreshToken string `json:"refresh_token"`
	ReturnPath   string `json:"return_path"`
}

// HandoffMintResponse carries the raw token. It is only ever returned here.
type HandoffMintResponse struct {
	HandoffToken string `json:"handoff_token"`
	ExpiresIn    int64  `json:"expires_in"`
	ReturnPath   string `json:"return_path"`
}

// HandoffPreviewRequest is POST /auth/handoff/preview.
type HandoffPreviewRequest struct {
	Token string `json:"token"`
}

// Values of HandoffPreviewResponse.CurrentAccount.
const (
	HandoffAccountNone  = "none"
	HandoffAccountSame  = "same"
	HandoffAccountOther = "other"
)

// HandoffPreviewResponse describes where an unused token leads.
type HandoffPreviewResponse struct {
	EmailMasked string `json:"email_masked"`
	ExpiresIn   int64  `json:"expires_in"`
	ReturnPath  string `json:"return_path"`
	// CurrentAccount compares the request's access token with the target.
	CurrentAccount string `json:"current_account"`
	// SameNetwork is false when this request comes from another address than
	// the mint did. Mobile networks can change it, so it is a hint only.
	SameNetwork bool `json:"same_network"`
}

// HandoffExchangeRequest is POST /auth/handoff/exchange.
type HandoffExchangeRequest struct {
	Token string `json:"token"`
	// Confirm is true after the person accepted the previewed account.
	Confirm bool `json:"confirm"`
	// ReplaceAccount is true after the person agreed to leave another account
	// that is signed in on this browser.
	ReplaceAccount bool `json:"replace_account"`
}
