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

func TestGentleProductGuidance_CalmFirstRednessOnly_CautionsUnchanged(t *testing.T) {
	guidance, _ := BuildOnboardingProductGuidance(
		PhaseCalmFirst, SeverityMild, "dry",
		[]string{"redness"}, []string{"redness_irritation"}, "vi",
	)
	before := make([]string, len(guidance))
	for i := range guidance {
		before[i] = guidance[i].Caution
	}
	polished, _ := polishOnboardingGentleProductGuidance(
		append([]dto.ProductGuidanceItem(nil), guidance...),
		nil, PhaseCalmFirst, "dry", []string{"redness"}, []string{"redness_irritation"}, "vi",
		onboardingProductGuidanceOpts{GentleSkin: true, HasAcne: false},
	)
	for i := range polished {
		if polished[i].Caution != before[i] {
			t.Fatalf("step %s caution changed:\nwas %q\ngot %q", polished[i].Step, before[i], polished[i].Caution)
		}
	}
}

func TestGentleProductGuidance_108Like_TreatCautionNoMun(t *testing.T) {
	out := sample108LikeResponse()
	guidance, _ := BuildOnboardingProductGuidance(
		out.Phase, out.SeverityLevel, out.SkinTypeGuess, out.Concerns, out.ConcernTypes, "vi", out.PrimaryRegions...,
	)
	guidance, _ = polishOnboardingGentleProductGuidance(
		guidance, nil, out.Phase, out.SkinTypeGuess, out.Concerns, out.ConcernTypes, "vi",
		onboardingProductGuidanceOpts{GentleSkin: true, HasAcne: false},
	)
	for _, g := range guidance {
		if g.Step != "treat" {
			continue
		}
		if strings.Contains(strings.ToLower(g.Caution), "mụn") || strings.Contains(strings.ToLower(g.Caution), "mun") {
			t.Fatalf("treat caution must not mention mụn: %q", g.Caution)
		}
	}
}

func TestGentleProductGuidance_112Like_TreatCautionMentionsStrongAcneOnce(t *testing.T) {
	out := sample112LikeResponse()
	guidance, _ := BuildOnboardingProductGuidance(
		out.Phase, out.SeverityLevel, out.SkinTypeGuess, out.Concerns, out.ConcernTypes, "vi", out.PrimaryRegions...,
	)
	guidance, _ = polishOnboardingGentleProductGuidance(
		guidance, nil, out.Phase, out.SkinTypeGuess, out.Concerns, out.ConcernTypes, "vi",
		onboardingProductGuidanceOpts{GentleSkin: true, HasAcne: true},
	)
	var treatCaution string
	for _, g := range guidance {
		if g.Step == "treat" {
			treatCaution = g.Caution
			break
		}
	}
	if !strings.Contains(treatCaution, "thuốc trị mụn mạnh") {
		t.Fatalf("treat caution should mention thuốc trị mụn mạnh: %q", treatCaution)
	}
	if strings.Count(treatCaution, "thuốc trị mụn mạnh") != 1 {
		t.Fatalf("expected one mention of thuốc trị mụn mạnh: %q", treatCaution)
	}
}

func TestPolishUseAvoid_Sensitive_KeepsCeramideMoisturizer(t *testing.T) {
	issues := []dto.OnboardingSkinIssue{
		{
			ID: "dryness", Level: "moderate",
			Use:   []string{"Kem dưỡng có ceramide", "Sữa rửa mặt dịu nhẹ không hương liệu"},
			Avoid: []string{"a", "b"},
		},
	}
	out := &dto.OnboardingSkinAnalyzeResponse{
		SkinTypeGuess: "sensitive",
		Issues:        issues,
	}
	p := onboardingUseAvoidPolishParamsFromResponse(out, "vi", OnboardingCoachUserAnswers{})
	polishOnboardingIssuesUseAvoidLists(&issues, p)
	if len(issues[0].Use) == 0 {
		t.Fatal("expected use items")
	}
	if issues[0].Use[0] != "Kem dưỡng có ceramide" {
		t.Fatalf("safe ceramide line should stay, got %v", issues[0].Use)
	}
}

func TestGentleProductGuidance_CautionAppend_Idempotent(t *testing.T) {
	in := "Da đang viêm vẫn cần chống nắng. Tạm bỏ sản phẩm trị mạnh — đừng bỏ kem chống nắng."
	once := appendOnboardingGentleSkinCaution(in, false, false)
	if once != in {
		t.Fatalf("should not append when trị mạnh already present: %q", once)
	}
	twice := appendOnboardingGentleSkinCaution(once, false, false)
	if twice != once {
		t.Fatalf("idempotent: %q -> %q", once, twice)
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
