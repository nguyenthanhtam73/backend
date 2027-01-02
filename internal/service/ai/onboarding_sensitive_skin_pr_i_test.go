package ai

import (
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func sample108LikeResponse() dto.OnboardingSkinAnalyzeResponse {
	return dto.OnboardingSkinAnalyzeResponse{
		SkinTypeGuess: "dry",
		Phase:         PhaseCanAddActive,
		SeverityLevel: SeverityMild,
		Concerns:      []string{"dryness", "redness"},
		ConcernTypes:  []string{"dryness", "redness_irritation"},
		Issues: []dto.OnboardingSkinIssue{
			{ID: "redness", Level: "moderate", Use: []string{"Tinh chất BHA nhẹ (giúp da mịn hơn)"}},
			{ID: "dryness", Level: "moderate", Use: []string{"Kem dưỡng có ceramide"}},
			{ID: "texture", Level: "mild", Use: []string{"Sữa rửa mặt có BHA nhẹ buổi tối (làm sạch sâu lỗ chân lông)"}},
		},
	}
}

func sample112LikeResponse() dto.OnboardingSkinAnalyzeResponse {
	return dto.OnboardingSkinAnalyzeResponse{
		SkinTypeGuess: "normal",
		Phase:         PhaseCanAddActive,
		SeverityLevel: SeverityMild,
		Concerns:      []string{"acne", "redness"},
		ConcernTypes:  []string{"inflammatory_acne", "redness_irritation"},
		Issues: []dto.OnboardingSkinIssue{
			{ID: "acne", Level: "moderate", Use: []string{"Gel rửa mặt có BHA (giúp thông thoáng lỗ chân lông)"}},
			{ID: "redness", Level: "moderate", Use: []string{"Kem dưỡng làm dịu"}},
		},
	}
}

func TestOnboardingSensitiveSkinSignal_108Like(t *testing.T) {
	out := sample108LikeResponse()
	sensitive, rednessLight := onboardingSensitiveSkinSignal(&out, OnboardingCoachUserAnswers{})
	if !sensitive {
		t.Fatal("108-like dry+redness+dryness tiles should be sensitive")
	}
	if rednessLight {
		t.Fatal("full sensitive should not set rednessLight")
	}
}

func TestPolishUseAvoid_108Like_DropsBHA(t *testing.T) {
	out := sample108LikeResponse()
	issues := append([]dto.OnboardingSkinIssue(nil), out.Issues...)
	p := onboardingUseAvoidPolishParamsFromResponse(&out, "vi", OnboardingCoachUserAnswers{})
	polishOnboardingIssuesUseAvoidLists(&issues, p)
	for _, iss := range issues {
		for _, u := range iss.Use {
			if strings.Contains(strings.ToLower(u), "bha") {
				t.Fatalf("108-like use list still has BHA on %s: %q", iss.ID, u)
			}
		}
	}
}

func TestProductGuidance_108Like_NoMiracleTonerOnTreat(t *testing.T) {
	out := sample108LikeResponse()
	guidance, _ := BuildOnboardingProductGuidance(
		out.Phase, out.SeverityLevel, out.SkinTypeGuess, out.Concerns, out.ConcernTypes, "vi", out.PrimaryRegions...,
	)
	guidance, suggestions := polishOnboardingGentleProductGuidance(
		guidance, nil, out.Phase, out.SkinTypeGuess, out.Concerns, out.ConcernTypes, "vi",
		onboardingProductGuidanceOpts{GentleSkin: true, HasAcne: false},
	)
	assertNoMiracleTonerAffiliate(t, guidance, suggestions)
}

func TestProductGuidance_112Like_NoMiracleToner_TreatAffiliateSafe(t *testing.T) {
	out := sample112LikeResponse()
	guidance, _ := BuildOnboardingProductGuidance(
		out.Phase, out.SeverityLevel, out.SkinTypeGuess, out.Concerns, out.ConcernTypes, "vi", out.PrimaryRegions...,
	)
	opts := onboardingProductGuidanceOpts{GentleSkin: true, HasAcne: true}
	guidance, suggestions := polishOnboardingGentleProductGuidance(
		guidance, nil, out.Phase, out.SkinTypeGuess, out.Concerns, out.ConcernTypes, "vi", opts,
	)
	assertNoMiracleTonerAffiliate(t, guidance, suggestions)
	for _, g := range guidance {
		id := strings.TrimSpace(g.AffiliateProductID)
		if id == "" {
			continue
		}
		if !onboardingGuidanceAffiliatePassesGentleSafety(g, true) {
			t.Fatalf("affiliate %q on step %s failed gentle safety", id, g.Step)
		}
	}
	var treat *dto.ProductGuidanceItem
	for i := range guidance {
		if guidance[i].Step == "treat" {
			treat = &guidance[i]
			break
		}
	}
	if treat == nil {
		t.Fatal("expected treat guidance card")
	}
	if treat.AffiliateProductID == "some-by-mi-miracle-toner" {
		t.Fatal("treat must not use miracle toner")
	}
	if treat.AffiliateProductID != "" && !catalogEntryMatchesGentleTreatRole(affiliateByID(treat.AffiliateProductID), true) {
		t.Fatalf("treat affiliate %q is not a gentle treat role", treat.AffiliateProductID)
	}
}

func assertNoMiracleTonerAffiliate(t *testing.T, guidance []dto.ProductGuidanceItem, suggestions []dto.ProductSuggestion) {
	t.Helper()
	for _, g := range guidance {
		if g.AffiliateProductID == "some-by-mi-miracle-toner" || strings.Contains(strings.ToLower(g.ProductName), "miracle toner") {
			t.Fatalf("guidance treat/catalog leak: %+v", g)
		}
	}
	for _, s := range suggestions {
		if s.ProductID == "some-by-mi-miracle-toner" {
			t.Fatalf("suggestion still has miracle toner: %+v", s)
		}
	}
}

func onboardingGuidanceAffiliatePassesGentleSafety(g dto.ProductGuidanceItem, hasAcne bool) bool {
	id := strings.TrimSpace(g.AffiliateProductID)
	if id == "" {
		return true
	}
	entry := affiliateByID(id)
	return catalogEntryAllowedForGentleGuidanceStep(entry, g.Step, hasAcne)
}

func affiliateByID(id string) affiliateCatalogEntry {
	rows, _ := loadAffiliateCatalog()
	for _, r := range rows {
		if r.ID == id {
			return r
		}
	}
	return affiliateCatalogEntry{ID: id}
}

func TestOnboardingSensitiveSkinSignal_RednessLightOnly(t *testing.T) {
	out := &dto.OnboardingSkinAnalyzeResponse{
		SkinTypeGuess: "oily",
		Issues: []dto.OnboardingSkinIssue{
			{ID: "redness", Level: "moderate"},
			{ID: "acne", Level: "mild"},
		},
	}
	sensitive, rednessLight := onboardingSensitiveSkinSignal(out, OnboardingCoachUserAnswers{})
	if sensitive {
		t.Fatal("oily+acne+moderate redness without dryness should not be full sensitive")
	}
	if !rednessLight {
		t.Fatal("expected rednessLight")
	}
}

func TestPolishUseAvoid_OilyAcneControlStillAllowsBHA(t *testing.T) {
	issues := []dto.OnboardingSkinIssue{
		{ID: "acne", Level: "moderate", Use: []string{"Gel rửa mặt có BHA (giúp thông thoáng lỗ chân lông)"}},
		{ID: "oily", Level: "moderate"},
	}
	out := &dto.OnboardingSkinAnalyzeResponse{SkinTypeGuess: "oily", Issues: issues, Phase: PhaseCanAddActive}
	p := onboardingUseAvoidPolishParamsFromResponse(out, "vi", OnboardingCoachUserAnswers{})
	polishOnboardingIssuesUseAvoidLists(&issues, p)
	hasBHA := false
	for _, u := range issues[0].Use {
		if strings.Contains(strings.ToLower(u), "bha") {
			hasBHA = true
		}
	}
	if !hasBHA {
		t.Fatal("oily acne control without redness signal should keep BHA option")
	}
}
