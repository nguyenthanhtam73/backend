package dto

import (
	"time"

	"github.com/dadiary/backend/internal/domain"
)

// CreateWardrobeProductRequest is POST /wardrobe/products body.
type CreateWardrobeProductRequest struct {
	Name     string `json:"name"`
	Brand    string `json:"brand,omitempty"`
	Category string `json:"category,omitempty"`
	Notes    string `json:"notes,omitempty"`
	// OpenedAt is an optional ISO date (YYYY-MM-DD) when the user opened the product.
	OpenedAt string `json:"opened_at,omitempty"`
	// PAOMonths is the period after opening in months (1..60). 0 means not set.
	PAOMonths *int `json:"pao_months,omitempty"`
	// ExpiresAt is an optional ISO date (YYYY-MM-DD) printed on the package.
	ExpiresAt string `json:"expires_at,omitempty"`
	// UsageTime is "morning", "evening", "both", or empty.
	UsageTime string `json:"usage_time,omitempty"`
	// UsageTip is a short usage note, cut to 500 characters.
	UsageTip string `json:"usage_tip,omitempty"`
}

// UpdateWardrobeProductRequest is PATCH /wardrobe/products/:id body.
type UpdateWardrobeProductRequest struct {
	Name     string `json:"name"`
	Brand    string `json:"brand,omitempty"`
	Category string `json:"category,omitempty"`
	Notes    string `json:"notes,omitempty"`
	// OpenedAt is an optional ISO date (YYYY-MM-DD). Empty string clears the date.
	OpenedAt string `json:"opened_at,omitempty"`
	// The fields below are pointers so that a client which does not send them
	// (or sends null) keeps the stored value.

	// PAOMonths is 1..60. 0 clears it.
	PAOMonths *int `json:"pao_months,omitempty"`
	// ExpiresAt is YYYY-MM-DD. Empty string clears it.
	ExpiresAt *string `json:"expires_at,omitempty"`
	// UsageTime is "morning", "evening", or "both". Empty string clears it.
	UsageTime *string `json:"usage_time,omitempty"`
	// UsageTip is cut to 500 characters. Empty string clears it.
	UsageTip *string `json:"usage_tip,omitempty"`
}

// WardrobeProductResponse is one item in GET /wardrobe.
type WardrobeProductResponse struct {
	ID        string `json:"id"`
	UserID    string `json:"user_id"`
	Name      string `json:"name"`
	Brand     string `json:"brand,omitempty"`
	Category  string `json:"category,omitempty"`
	Notes     string `json:"notes,omitempty"`
	OpenedAt  string `json:"opened_at,omitempty"`
	PAOMonths *int   `json:"pao_months,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"`
	UsageTime string `json:"usage_time,omitempty"`
	UsageTip  string `json:"usage_tip,omitempty"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	// Insight is the cabinet card. Omitted until POST /wardrobe/products/:id/insight.
	// Frontend /cabinet reads these fields; see WardrobeProductInsight.
	Insight   *WardrobeProductInsight `json:"insight,omitempty"`
	InsightAt string                  `json:"insight_at,omitempty"`
}

// WardrobeListResponse wraps the cabinet list.
type WardrobeListResponse struct {
	Products []WardrobeProductResponse `json:"products"`
}

// WardrobeLabelScanResponse is the AI suggestion from POST /wardrobe/products/scan.
// Client must confirm / edit before POST /wardrobe/products — nothing is persisted here.
type WardrobeLabelScanResponse struct {
	Name       string  `json:"name"`
	Brand      string  `json:"brand"`
	Category   string  `json:"category"`
	Notes      string  `json:"notes,omitempty"`
	Confidence float64 `json:"confidence,omitempty"`
}

// WardrobeProductFromDomain maps domain row to API.
func WardrobeProductFromDomain(p *domain.SkincareProduct) WardrobeProductResponse {
	if p == nil {
		return WardrobeProductResponse{}
	}
	out := WardrobeProductResponse{
		ID:        p.ID.String(),
		UserID:    p.UserID.String(),
		Name:      p.Name,
		Brand:     p.Brand,
		Category:  p.Category,
		Notes:     p.Notes,
		PAOMonths: p.PAOMonths,
		UsageTime: p.UsageTime,
		UsageTip:  p.UsageTip,
		CreatedAt: p.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt: p.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if p.OpenedAt != nil {
		out.OpenedAt = p.OpenedAt.UTC().Format("2006-01-02")
	}
	if p.ExpiresAt != nil {
		out.ExpiresAt = p.ExpiresAt.UTC().Format("2006-01-02")
	}
	if insight := MapStoredWardrobeInsight(p.Insight); insight != nil {
		out.Insight = insight
		if p.InsightAt != nil {
			out.InsightAt = p.InsightAt.UTC().Format(time.RFC3339)
		}
	}
	return out
}
