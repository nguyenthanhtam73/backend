package handler

import (
	"context"
	"testing"

	"github.com/dadiary/backend/internal/dto"
	"github.com/google/uuid"
)

// AnalyzeSkin only calls ai.OnboardingSkinAnalyze then stripOnboardingAnalyzeAds (no-op).
// Insufficient photos must not gain product_guidance in the handler after AI scrub.
func TestAnalyzeSkinHandler_DoesNotAddProductGuidanceWhenPhotoInsufficient(t *testing.T) {
	t.Parallel()
	out := &dto.OnboardingSkinAnalyzeResponse{
		ProductGuidance:    []dto.ProductGuidanceItem{},
		ProductSuggestions: []dto.ProductSuggestion{},
	}
	out.PhotoQuality.Sufficient = false

	stripOnboardingAnalyzeAds(context.Background(), nil, uuid.Nil, out, "vi")

	if len(out.ProductGuidance) != 0 || len(out.ProductSuggestions) != 0 {
		t.Fatalf("handler must not add product fields: guidance=%#v suggestions=%#v", out.ProductGuidance, out.ProductSuggestions)
	}
}
