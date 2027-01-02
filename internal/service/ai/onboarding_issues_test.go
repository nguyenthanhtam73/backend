package ai

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func TestAlignSummary_AutoFilledTilesExempt(t *testing.T) {
	t.Parallel()
	summary := "Vài nốt mụn nhỏ ở cằm."
	issues := []dto.OnboardingSkinIssue{
		{ID: "acne", Level: "mild", Why: "x"},
		{ID: "dark_spots", Level: "mild", Why: "y", AutoFilled: true},
	}
	got := alignOnboardingSummaryWithIssues(summary, issues, "vi", true, nil)
	if got != summary {
		t.Fatalf("got %q", got)
	}
}

func TestMapConcernTypeToOnboardingIssueID(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"inflammatory_acne": "acne",
		"comedones":         "acne",
		"pih":               "dark_spots",
		"oiliness":          "oily",
		"uneven_tone":       "uneven_tone",
		"wrinkles":          "fine_lines",
		"dry_lips":          "",
	}
	for in, want := range cases {
		if got := MapConcernTypeToOnboardingIssueID(in); got != want {
			t.Fatalf("%s -> %q want %q", in, got, want)
		}
	}
}

func TestNormalizeOnboardingIssueID_FallsBackToConcernType(t *testing.T) {
	t.Parallel()
	raw := []onboardingIssueRaw{{
		ID: "pih", Level: "mild", Why: "Vài đốm thâm nhẹ.",
	}}
	got := normalizeOnboardingIssuesFromModel(raw, "vi")
	if len(got) != 1 || got[0].ID != "dark_spots" {
		t.Fatalf("%+v", got)
	}
}

func TestNormalizeOnboardingIssues_NoInferredZones(t *testing.T) {
	t.Parallel()
	raw := []onboardingIssueRaw{{
		ID: "acne", Level: "moderate", Zones: nil,
		Why:   "Vài nốt đỏ nhẹ trên cằm.",
		Use:   []string{"gel rửa mặt dịu nhẹ"},
		Avoid: []string{"nặn mụn"},
	}}
	got := normalizeOnboardingIssuesFromModel(raw, "vi")
	if len(got) != 1 || len(got[0].Zones) != 0 {
		t.Fatalf("zones must stay empty slice: %+v", got)
	}
}

func TestNormalizeOnboardingIssueZones_ExactOnly(t *testing.T) {
	t.Parallel()
	for _, junk := range []string{"normal", "mascara", "chamomile"} {
		got := normalizeOnboardingIssueZones([]string{junk})
		if len(got) != 0 {
			t.Fatalf("%q -> %+v", junk, got)
		}
	}
	got := normalizeOnboardingIssueZones([]string{"trán và má"})
	want := []string{"forehead", "cheeks"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

func TestFinalizeOnboardingIssues_NoSynthesizeFromConcernTypes(t *testing.T) {
	t.Parallel()
	got := finalizeOnboardingIssues(nil, true, "vi", nil)
	if got == nil || len(got) != 0 {
		t.Fatalf("want empty slice, got %+v", got)
	}
}

func TestFinalizeOnboardingIssues_InsufficientPhoto(t *testing.T) {
	t.Parallel()
	raw := []onboardingIssueRaw{{ID: "acne", Level: "mild", Why: "Nốt đỏ."}}
	got := finalizeOnboardingIssues(raw, false, "vi", nil)
	if len(got) != 0 {
		t.Fatalf("want [], got %+v", got)
	}
}

func TestNormalizeOnboardingIssues_DenseLevelMarked(t *testing.T) {
	t.Parallel()
	raw := []onboardingIssueRaw{{ID: "acne", Level: "dense", Why: "Nhiều nốt đỏ."}}
	got := normalizeOnboardingIssuesFromModel(raw, "vi")
	if len(got) != 1 || got[0].Level != "marked" {
		t.Fatalf("%+v", got)
	}
}

func TestAlignSummary_KeepsModelSummaryFixtures(t *testing.T) {
	t.Parallel()
	cases := []struct {
		id      string
		summary string
	}{
		{"acne", "Trên ảnh thấy vài nốt đỏ nhỏ ở cằm."},
		{"acne", "Má bạn đang có mụn ẩn, bề mặt hơi gồ ghề."},
		{"dark_spots", "Có vài đốm thâm sau mụn ở má."},
	}
	for _, tc := range cases {
		issues := []dto.OnboardingSkinIssue{{ID: tc.id, Level: "mild", Why: "x"}}
		got := alignOnboardingSummaryWithIssues(tc.summary, issues, "vi", true, nil)
		if got != tc.summary {
			t.Fatalf("id=%s keep %q got %q", tc.id, tc.summary, got)
		}
	}
}

func TestAlignSummary_KhoDoesNotMatchKhong(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "dryness", Level: "mild", Why: "x"}}
	// «không đều màu» is an issue phrase, not a negation — sentence dropped for phantom uneven_tone.
	summary := "Da không đều màu ở hai má."
	got := alignOnboardingSummaryWithIssues(summary, issues, "vi", true, nil)
	if got == summary {
		t.Fatal("phantom uneven_tone mention must fall back")
	}
	// dryness keyword "khô" alone must not stick if only uneven_tone in list
	unevenOnly := []dto.OnboardingSkinIssue{{ID: "uneven_tone", Level: "mild", Why: "x"}}
	badDry := "Da bạn hơi khô."
	got2 := alignOnboardingSummaryWithIssues(badDry, unevenOnly, "vi", true, nil)
	if strings.Contains(strings.ToLower(got2), "khô") && !strings.Contains(strings.ToLower(got2), "đều màu") {
		t.Fatalf("fallback should follow uneven_tone: %q", got2)
	}
}

func TestAlignSummary_RequiresTopIssueNotSecondOnly(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "acne", Level: "mild", Why: "x"},
		{ID: "dark_spots", Level: "mild", Why: "y"},
	}
	onlySecond := "Có vài vùng thâm sẫm ở má."
	got := alignOnboardingSummaryWithIssues(onlySecond, issues, "vi", true, nil)
	if got == onlySecond {
		t.Fatal("summary must mention top issue acne")
	}
	if !strings.Contains(strings.ToLower(got), "mụn") {
		t.Fatalf("got %q", got)
	}
}

func TestAlignSummary_FallbackWhenPhantomIssue(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "acne", Level: "mild", Why: "Nốt đỏ trên cằm."},
	}
	bad := "Da bạn đang khô và bong tróc nhiều."
	got := alignOnboardingSummaryWithIssues(bad, issues, "vi", true, nil)
	if strings.Contains(strings.ToLower(got), "khô") {
		t.Fatalf("fallback should track issues only: %q", got)
	}
	if !strings.Contains(got, "mụn") {
		t.Fatalf("must mention top issue: %q", got)
	}
}

func TestSummaryPhrases_LineNotOutlineEN(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "x"}}
	got := alignOnboardingSummaryWithIssues("The outline looks smooth overall.", issues, "en", true, nil)
	if got == "The outline looks smooth overall." {
		t.Fatal("bare word line inside outline must not count as fine_lines")
	}
}

func TestReplaceOnboardingPronouns(t *testing.T) {
	t.Parallel()
	cases := []struct{ in, want string }{
		{"Tao thấy vài nốt mụn.", "Mình thấy vài nốt mụn."},
		{"MÀY có mụn ở má.", "BẠN có mụn ở má."},
		{"Da của mày hơi khô, tao nghĩ nên dưỡng ẩm.", "Da của bạn hơi khô, mình nghĩ nên dưỡng ẩm."},
		{"Sữa rửa mặt tạo bọt dịu nhẹ", "Sữa rửa mặt tạo bọt dịu nhẹ"},
		{"Mua trên taobao", "Mua trên taobao"},
	}
	for _, tc := range cases {
		got := replaceOnboardingPronouns(tc.in)
		if got != tc.want {
			t.Fatalf("in %q\ngot %q\nwant %q", tc.in, got, tc.want)
		}
	}
}

func TestScrubBrandMentionsFromOnboardingLine(t *testing.T) {
	t.Parallel()
	keep := []string{
		"Sữa rửa mặt tạo bọt dịu nhẹ",
		"Sữa rửa mặt dưỡng ẩm",
	}
	for _, line := range keep {
		if got := scrubBrandMentionsFromOnboardingLine(line, "en", false); got != line {
			t.Fatalf("%q -> %q", line, got)
		}
	}
	if got := scrubBrandMentionsFromOnboardingLine("Serum The Ordinary niacinamide", "en", false); got != "" {
		t.Fatalf("brand sentence dropped entirely, got %q", got)
	}
	if scrubBrandMentionsFromOnboardingLine("An ordinary gentle cleanser", "en", false) != "An ordinary gentle cleanser" {
		t.Fatal("lowercase ordinary must stay")
	}
}

func TestScrubBrandListItems_DropWholeItem(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"Dùng Paula's Choice hoặc innisfree",
		"Dùng toner của Klairs vào buổi tối",
	} {
		if got := scrubOnboardingListItemText(line, "vi"); got != "" {
			t.Fatalf("%q -> %q", line, got)
		}
	}
}

func TestNormalizeOnboardingConcernID_OilinessAlias(t *testing.T) {
	t.Parallel()
	got := NormalizeOnboardingCoachUserAnswers("", "oiliness,large_pores", "")
	if len(got.Concerns) != 2 || got.Concerns[0] != "oily" {
		t.Fatalf("%+v", got)
	}
}

func TestNormalizeOnboardingIssueZones_WholeLabelFirst(t *testing.T) {
	t.Parallel()
	got := normalizeOnboardingIssueZones([]string{"T-zone"})
	if len(got) != 1 || got[0] != "t_zone" {
		t.Fatalf("%v", got)
	}
	got = normalizeOnboardingIssueZones([]string{"vùng chữ T"})
	if len(got) != 1 || got[0] != "t_zone" {
		t.Fatalf("%v", got)
	}
	got = normalizeOnboardingIssueZones([]string{"trán–mũi–cằm"})
	if len(got) != 1 || got[0] != "t_zone" {
		t.Fatalf("%v", got)
	}
}

func TestNormalizeOnboardingIssueZones_CombinedPrimaryParts(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want []string
	}{
		{"má và t-zone", []string{"cheeks", "t_zone"}},
		{"má, T-zone", []string{"cheeks", "t_zone"}},
		{"trán / vùng chữ T", []string{"forehead", "t_zone"}},
	}
	for _, tc := range cases {
		got := normalizeOnboardingIssueZones([]string{tc.in})
		if len(got) != len(tc.want) {
			t.Fatalf("%q -> %v want %v", tc.in, got, tc.want)
		}
		for i := range tc.want {
			if got[i] != tc.want[i] {
				t.Fatalf("%q -> %v want %v", tc.in, got, tc.want)
			}
		}
	}
}

func TestDropBrandSentencesFromProse(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "dryness", Level: "mild", Why: "x"}}
	one := scrubOnboardingUserText("Vùng má có CeraVe.", "vi")
	if one != "" {
		t.Fatalf("got %q", one)
	}
	got := alignOnboardingSummaryWithIssues(one, issues, "vi", true, nil)
	if got == "" || got == one {
		t.Fatalf("expected deterministic summary, got %q", got)
	}
	two := scrubOnboardingUserText("Da hơi khô ở má. Nên dùng kem CeraVe.", "vi")
	if two != "Da hơi khô ở má." {
		t.Fatalf("got %q", two)
	}
	out := &dto.OnboardingSkinAnalyzeResponse{
		Issues: []dto.OnboardingSkinIssue{{ID: "dryness", Level: "mild", Why: "Vùng má có CeraVe."}},
	}
	scrubOnboardingResponseVoice(out, "vi")
	if len(out.Issues) != 0 {
		t.Fatalf("issue dropped when why empty: %+v", out.Issues)
	}
}

func TestSplitBrandSentences_DecimalEllipsisVVSemicolon(t *testing.T) {
	t.Parallel()
	brands := onboardingBrandNamesForLocale("vi")
	cases := []struct{ in, want string }{
		{"Da khô khoảng 2.5 vùng. Dùng CeraVe nhé.", "Da khô khoảng 2.5 vùng."},
		{"Da khô ở má, dùng kem 2.5% của CeraVe. Trán ổn.", "Trán ổn."},
		{"Da khô ở má v.v. Dùng kem CeraVe.", "Da khô ở má v.v."},
		{"Da khô ở má... trán ổn. Dùng CeraVe.", "Da khô ở má... trán ổn."},
		{"Da khô; dùng CeraVe; má ổn.", "Da khô; má ổn."},
	}
	for i, tc := range cases {
		got := strings.TrimSpace(dropBrandSentencesFromProse(tc.in, brands))
		if got != tc.want {
			t.Fatalf("%d: got %q want %q", i, got, tc.want)
		}
	}
}

func TestAlignSummary_NegationHardRuleMustReplace(t *testing.T) {
	t.Parallel()
	replace := []struct {
		locale string
		ids    []string
		s      string
	}{
		{"vi", []string{"acne"}, "Da không hề có mụn."},
		{"vi", []string{"acne"}, "Da chẳng có mụn nào."},
		{"vi", []string{"acne"}, "Không thấy mụn viêm hay mụn ẩn."},
		{"vi", []string{"redness"}, "Da không đỏ."},
		{"en", []string{"oily"}, "Skin isn't oily."},
		{"vi", []string{"redness", "acne"}, "Má hơi đỏ nhưng không có mụn."},
		{"en", []string{"acne", "dryness"}, "No breakouts, slightly dry cheeks."},
		{"vi", []string{"acne"}, "Da đâu có mụn."},
		{"vi", []string{"acne"}, "Da ko có mụn."},
		{"vi", []string{"acne"}, "Mụn đã hết."},
		{"vi", []string{"acne"}, "Da sạch mụn."},
		{"en", []string{"acne"}, "Skin looks acne-free."},
	}
	for _, tc := range replace {
		issues := make([]dto.OnboardingSkinIssue, len(tc.ids))
		for i, id := range tc.ids {
			issues[i] = dto.OnboardingSkinIssue{ID: id, Level: "mild", Why: "x"}
		}
		got := alignOnboardingSummaryWithIssues(tc.s, issues, tc.locale, true, nil)
		if got == tc.s {
			t.Fatalf("must replace %q", tc.s)
		}
	}
}

func TestAlignSummary_NegationHardRule_KeepWithoutNegation(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "x"}}
	summary := "Có vài nốt mụn ở cằm."
	got := alignOnboardingSummaryWithIssues(summary, issues, "vi", true, nil)
	if got != summary {
		t.Fatalf("keep %q got %q", summary, got)
	}
}

func TestAlignSummary_EmptySummaryEmptyIssues_Neutral(t *testing.T) {
	t.Parallel()
	got := alignOnboardingSummaryWithIssues("", nil, "vi", true, nil)
	if got != neutralEmptyOnboardingSummary("vi") {
		t.Fatalf("vi: %q", got)
	}
	got = alignOnboardingSummaryWithIssues("", nil, "en", true, nil)
	if got != neutralEmptyOnboardingSummary("en") {
		t.Fatalf("en: %q", got)
	}
	got = alignOnboardingSummaryWithIssues("", nil, "vi", false, nil)
	if got != insufficientPhotoOnboardingSummary("vi", nil) {
		t.Fatalf("insufficient vi: %q", got)
	}
}

func TestInsufficientPhotoOnboardingSummary_EmptyTipReturnsLeadOnly(t *testing.T) {
	t.Parallel()
	for _, lead := range []string{insufficientPhotoLeadSentence("vi"), insufficientPhotoLeadSentence("en")} {
		got := joinInsufficientPhotoLeadAndTip(lead, "")
		if got != lead {
			t.Fatalf("got %q want %q", got, lead)
		}
		if strings.HasSuffix(got, "..") {
			t.Fatalf("double period: %q", got)
		}
	}
}

func TestInsufficientPhotoOnboardingSummary_ViWithPoorTip(t *testing.T) {
	t.Parallel()
	tips := onboardingPhotoQualityTips("vi", true)
	got := insufficientPhotoOnboardingSummary("vi", tips)
	want := "Ảnh chưa đủ rõ để đọc da. " + tips[0]
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestInsufficientPhotoOnboardingSummary_ViWithoutTipUsesDefaultPoor(t *testing.T) {
	t.Parallel()
	got := insufficientPhotoOnboardingSummary("vi", nil)
	want := insufficientPhotoOnboardingSummary("vi", onboardingPhotoQualityTips("vi", true))
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if !strings.HasPrefix(got, "Ảnh chưa đủ rõ để đọc da. ") {
		t.Fatalf("lead missing: %q", got)
	}
}

func TestInsufficientPhotoOnboardingSummary_EnWithTip(t *testing.T) {
	t.Parallel()
	tips := onboardingPhotoQualityTips("en", true)
	got := insufficientPhotoOnboardingSummary("en", tips)
	want := "This photo isn't clear enough to read your skin. " + tips[0]
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestInsufficientPhotoOnboardingSummary_MakeupFilterTip(t *testing.T) {
	t.Parallel()
	tips := ClarifyRetakeTips(PhotoLimitedReasonMakeupFilter, "vi")
	got := insufficientPhotoOnboardingSummary("vi", tips)
	if !strings.HasPrefix(got, "Ảnh chưa đủ rõ để đọc da. ") || !strings.Contains(got, tips[0]) {
		t.Fatalf("got %q", got)
	}
}

func TestInsufficientPhotoOnboardingSummary_UnreadableTip(t *testing.T) {
	t.Parallel()
	tips := onboardingUnreadablePhotoTips("en")
	got := insufficientPhotoOnboardingSummary("en", tips)
	if !strings.HasPrefix(got, "This photo isn't clear enough to read your skin. ") || !strings.Contains(got, tips[0]) {
		t.Fatalf("got %q", got)
	}
}

func TestScrubOnboardingUserText_ReplacesRoutineVI(t *testing.T) {
	t.Parallel()
	got := scrubOnboardingUserText("Bắt đầu routine sáng đơn giản.", "vi")
	if strings.Contains(strings.ToLower(got), "routine") {
		t.Fatalf("%q", got)
	}
	if !strings.Contains(got, "các bước chăm da") {
		t.Fatal(got)
	}
}

func TestAlignSummary_ENKeepsNaturalWording(t *testing.T) {
	t.Parallel()
	cases := []struct {
		id, summary string
	}{
		{"acne", "A few small breakouts on the chin."},
		{"redness", "Mild redness on both cheeks."},
		{"large_pores", "Visible pores on the nose."},
		{"uneven_tone", "Uneven skin tone on the cheeks."},
		{"texture", "Skin texture looks uneven."},
		{"fine_lines", "Fine lines near the eyes."},
		{"oily", "Forehead looks shiny and a bit greasy."},
		{"dryness", "Cheeks feel dry with flaky bits."},
		{"dark_spots", "A few dark marks on the cheeks."},
	}
	for _, tc := range cases {
		issues := []dto.OnboardingSkinIssue{{ID: tc.id, Level: "mild", Why: "x"}}
		got := alignOnboardingSummaryWithIssues(tc.summary, issues, "en", true, nil)
		if got != tc.summary {
			t.Fatalf("%s: keep %q got %q", tc.id, tc.summary, got)
		}
	}
}

func TestAlignSummary_VIKeepsRound2Fixtures(t *testing.T) {
	t.Parallel()
	cases := []struct {
		id, summary string
	}{
		{"dryness", "Má hơi khô và bong nhẹ."},
		{"redness", "Hai má đỏ nhẹ ở hai bên."},
		{"oily", "Da dầu ở trán và mũi."},
		{"oily", "Trán hơi nhờn."},
		{"texture", "Bề mặt má gồ ghề."},
	}
	for _, tc := range cases {
		issues := []dto.OnboardingSkinIssue{{ID: tc.id, Level: "mild", Why: "x"}}
		got := alignOnboardingSummaryWithIssues(tc.summary, issues, "vi", true, nil)
		if got != tc.summary {
			t.Fatalf("%s: keep %q got %q", tc.id, tc.summary, got)
		}
	}
}

func TestAlignSummary_TableKeepAndReplace(t *testing.T) {
	t.Parallel()
	keep := []struct {
		locale string
		id     string
		s      string
	}{
		{"vi", "acne", "Trên ảnh cằm có vài nốt đỏ nhỏ."},
		{"vi", "acne", "Da có mụn viêm rải rác ở trán."},
		{"vi", "dark_spots", "Thấy đốm thâm nhẹ hai bên má."},
		{"vi", "large_pores", "Lỗ chân lông to rõ ở mũi."},
		{"en", "acne", "Several small pimples on the chin."},
		{"en", "uneven_tone", "Uneven tone on the cheeks."},
		{"en", "redness", "Both cheeks look a bit red and smooth."},
		{"en", "texture", "Cheek texture looks rough."},
		{"en", "dark_spots", "Hyperpigmentation on the upper cheek."},
		{"en", "large_pores", "Enlarged pores on the nose."},
		{"en", "oily", "T-zone looks oily in the photo."},
	}
	for _, tc := range keep {
		issues := []dto.OnboardingSkinIssue{{ID: tc.id, Level: "mild", Why: "x"}}
		got := alignOnboardingSummaryWithIssues(tc.s, issues, tc.locale, true, nil)
		if got != tc.s {
			t.Fatalf("keep [%s] %q -> %q", tc.id, tc.s, got)
		}
	}
	replace := []struct {
		locale string
		id     string
		s      string
	}{
		{"vi", "acne", "Da bạn đang khô và bong tróc nhiều."},
		{"vi", "redness", "Trán có mụn viêm và bóng dầu."},
		{"en", "dark_spots", "A few breakouts and dry flaky skin."},
	}
	for _, tc := range replace {
		issues := []dto.OnboardingSkinIssue{{ID: tc.id, Level: "mild", Why: "x"}}
		got := alignOnboardingSummaryWithIssues(tc.s, issues, tc.locale, true, nil)
		if got == tc.s {
			t.Fatalf("must replace [%s] %q", tc.id, tc.s)
		}
	}
}

func TestAlignSummaryAfterScrub_PronounThenAgreement(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "Nốt đỏ."}}
	out := &dto.OnboardingSkinAnalyzeResponse{
		Issues:  issues,
		Summary: "Má mày có vài nốt đỏ nhỏ.",
	}
	out.PhotoQuality.Sufficient = true
	applyOnboardingPostVisionScrubAndAlign(out, "vi")
	if strings.Contains(strings.ToLower(out.Summary), "mày") {
		t.Fatalf("scrubbed %q", out.Summary)
	}
	if !strings.Contains(strings.ToLower(out.Summary), "nốt đỏ") && !strings.Contains(strings.ToLower(out.Summary), "mụn") {
		t.Fatalf("aligned %q", out.Summary)
	}
}

func TestInferOnboardingSuggestedGoal_PIHReturnsGlow(t *testing.T) {
	t.Parallel()
	got := inferOnboardingSuggestedGoal([]string{"hyperpigmentation"})
	if got != "glow" {
		t.Fatalf("got %q", got)
	}
}

func TestMapOnboardingConcerns_OmitsOilyFromLegacyList(t *testing.T) {
	t.Parallel()
	obs := dto.OnboardingSkinObservations{
		OverallSkinType: "combination",
		OilinessLevel:   "very_high",
		TZone:           "very_oily",
		AcneStatus:      "clear",
	}
	concerns := mapOnboardingConcerns([]string{"da dầu"}, obs)
	for _, c := range concerns {
		if c == "oily" {
			t.Fatalf("legacy concerns must omit oily: %v", concerns)
		}
	}
}

func TestOnboardingIssues_JSONEmptyArraysNotNull(t *testing.T) {
	t.Parallel()
	out := dto.OnboardingSkinAnalyzeResponse{Issues: []dto.OnboardingSkinIssue{}}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"issues":[]`) {
		t.Fatalf("%s", b)
	}
}

func TestDeterministicSummaryEnglish_EmptyIssuesAndWording(t *testing.T) {
	t.Parallel()
	if got := deterministicOnboardingSummaryFromIssues(nil, "en"); got != "" {
		t.Fatal(got)
	}
	issues := []dto.OnboardingSkinIssue{
		{ID: "acne", Level: "mild"},
		{ID: "oily", Level: "mild"},
	}
	got := deterministicOnboardingSummaryFromIssues(issues, "en")
	if strings.Contains(got, "main focuses") {
		t.Fatalf("wording: %q", got)
	}
	if !strings.Contains(got, "main thing Bé Da sees") {
		t.Fatalf("got %q", got)
	}
}

func TestNormalizeOnboardingCoachUserAnswers_EvenToneAndOily(t *testing.T) {
	t.Parallel()
	got := NormalizeOnboardingCoachUserAnswers("even_tone", "oily,large_pores", "combo")
	if got.Goal != "even_tone" || len(got.Concerns) != 2 || got.Concerns[0] != "oily" {
		t.Fatalf("%+v", got)
	}
	if friendlyOnboardingGoal("even_tone", "vi") != "đều màu da" {
		t.Fatal("goal label")
	}
}

func TestWardrobeGoalLabel_EvenTone(t *testing.T) {
	t.Parallel()
	if got := wardrobeGoalLabel("even_tone"); got != "Đều màu da" {
		t.Fatalf("%q", got)
	}
}

func TestOnboardingConcernNeedles_EvenTone(t *testing.T) {
	t.Parallel()
	needles := onboardingConcernNeedles("even_tone", nil)
	if len(needles) < 2 {
		t.Fatalf("%v", needles)
	}
}

func TestNormalizeOnboardingIssueLevel_UnknownDropped(t *testing.T) {
	t.Parallel()
	for _, lvl := range []string{"severe", "high"} {
		raw := []onboardingIssueRaw{{ID: "acne", Level: lvl, Why: "Nhiều nốt đỏ."}}
		got := normalizeOnboardingIssuesFromModel(raw, "vi")
		if len(got) != 0 {
			t.Fatalf("level %q should drop issue: %+v", lvl, got)
		}
	}
}

func TestNormalizeOnboardingIssueLevel_EmptyDefaultsMild(t *testing.T) {
	t.Parallel()
	for _, lvl := range []string{"", "   "} {
		raw := []onboardingIssueRaw{{ID: "acne", Level: lvl, Why: "Vài nốt đỏ."}}
		got := normalizeOnboardingIssuesFromModel(raw, "vi")
		if len(got) != 1 || got[0].Level != "mild" {
			t.Fatalf("level %q: %+v", lvl, got)
		}
	}
}

func TestNormalizeOnboardingSummary_AllowsEmpty(t *testing.T) {
	t.Parallel()
	if got := normalizeOnboardingSummary("", "", SeverityMild, "vi"); got != "" {
		t.Fatalf("got %q", got)
	}
	if got := normalizeSummary("", "Má đỏ.", SeverityMild, "vi", false); got == "" {
		t.Fatal("non-onboarding path should still default empty summary")
	}
}

func TestSplitOnboardingSentenceSpans_HonorificDrJart(t *testing.T) {
	t.Parallel()
	s := "Thử Dr. Jart cream; má hơi đỏ."
	spans := splitOnboardingSentenceSpans(s)
	if len(spans) != 2 {
		t.Fatalf("got %d spans", len(spans))
	}
	first := s[spans[0][0]:spans[0][1]]
	if !strings.Contains(first, "Dr. Jart") {
		t.Fatalf("first span %q", first)
	}
}

func TestSplitOnboardingSentenceSpans_HonorificMrsPGSThS(t *testing.T) {
	t.Parallel()
	s := "Mrs. Smith dùng PGS. Nguyễn và ThS. Lan. Má hơi đỏ."
	spans := splitOnboardingSentenceSpans(s)
	if len(spans) != 2 {
		t.Fatalf("got %d spans: %v", len(spans), spans)
	}
	first := s[spans[0][0]:spans[0][1]]
	if !strings.Contains(first, "Mrs.") || !strings.Contains(first, "PGS.") || !strings.Contains(first, "ThS.") {
		t.Fatalf("first span %q", first)
	}
}

func TestScrubOnboardingText_BetaWholeWordOnly(t *testing.T) {
	t.Parallel()
	if got := scrubOnboardingUserText("Có betaine dịu da.", "vi"); got == "" {
		t.Fatal("betaine must stay")
	}
	if got := scrubOnboardingUserText("Dùng Beta acid.", "vi"); got != "" {
		t.Fatalf("whole-word Beta banned, got %q", got)
	}
}

func TestEnsureOnboardingSkinAnalyzeSlices_MissingIssuesJSON(t *testing.T) {
	t.Parallel()
	var sa dto.OnboardingSkinAnalyzeResponse
	if err := json.Unmarshal([]byte(`{"summary":"ok"}`), &sa); err != nil {
		t.Fatal(err)
	}
	EnsureOnboardingSkinAnalyzeSlices(&sa)
	if sa.Issues == nil {
		t.Fatal("nil issues")
	}
	b, err := json.Marshal(sa)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"issues":[]`) {
		t.Fatalf("%s", b)
	}
}

func TestStripAffiliateFromOnboardingSnapshot_SkinAnalysisIssuesEmptyArray(t *testing.T) {
	t.Parallel()
	snap, _ := json.Marshal(map[string]any{
		"skin_analysis": map[string]any{"summary": "ok"},
	})
	out := StripAffiliateFromOnboardingSnapshot(snap, "vi")
	var parsed struct {
		SkinAnalysis struct {
			Issues []any `json:"issues"`
		} `json:"skin_analysis"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.SkinAnalysis.Issues == nil {
		t.Fatal("issues must not be null")
	}
}

func TestOnboardingAnalyzeFlow_EmptySummaryInsufficientPhoto(t *testing.T) {
	t.Parallel()
	raw := onboardingVisionRaw{
		PhotoQuality:     "poor",
		Summary:          "",
		SkinObservations: dto.OnboardingSkinObservations{OverallSkinType: "normal"},
		SeverityLevel:    "mild",
	}
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	applyOnboardingPostVisionScrubAndAlign(&out, "vi")
	want := insufficientPhotoOnboardingSummary("vi", out.PhotoQuality.Tips)
	if out.Summary != want {
		t.Fatalf("got %q want %q", out.Summary, want)
	}
}

func TestApplyPostVisionScrub_InsufficientPhotoScrubsPraiseSummary(t *testing.T) {
	t.Parallel()
	aiSummary := "Da bạn hiện tại rất mịn màng và không có dấu hiệu mụn hay kích ứng."
	tips := onboardingPhotoQualityTips("vi", true)
	out := &dto.OnboardingSkinAnalyzeResponse{
		Summary:              aiSummary,
		Issues:               []dto.OnboardingSkinIssue{},
		CoachingNotes:        "da bạn hiện tại đang ở trạng thái rất tốt và đã sẵn sàng",
		VisualObservations:   []string{"Da bạn trông mịn màng, khỏe"},
		DetailedObservations: "Không có vấn đề rõ trên ảnh.",
	}
	out.PhotoQuality.Sufficient = false
	out.PhotoQuality.LimitedReason = PhotoLimitedReasonMakeupFilter
	out.PhotoQuality.Tips = tips
	applyOnboardingPostVisionScrubAndAlign(out, "vi")
	if out.Summary == aiSummary {
		t.Fatalf("summary must be replaced, still %q", out.Summary)
	}
	if out.Summary != insufficientPhotoOnboardingSummary("vi", tips) {
		t.Fatalf("summary %q", out.Summary)
	}
	if len(out.Issues) != 0 {
		t.Fatalf("issues %#v", out.Issues)
	}
	for _, banned := range []string{"mịn màng", "rất tốt", "sẵn sàng", "khỏe", "ổn định", "không có vấn đề"} {
		if strings.Contains(strings.ToLower(out.CoachingNotes), banned) {
			t.Fatalf("coaching still praises %q in %q", banned, out.CoachingNotes)
		}
	}
	if !strings.Contains(out.CoachingNotes, "bạn") {
		t.Fatalf("coaching %q", out.CoachingNotes)
	}
	if !strings.Contains(out.CoachingNotes, tips[0]) {
		t.Fatalf("coaching should include tip %q in %q", tips[0], out.CoachingNotes)
	}
	if len(out.VisualObservations) != 0 || out.DetailedObservations != "" {
		t.Fatalf("visual=%v detailed=%q", out.VisualObservations, out.DetailedObservations)
	}
}

func TestApplyPostVisionScrub_InsufficientPhotoClearsIssues(t *testing.T) {
	t.Parallel()
	out := &dto.OnboardingSkinAnalyzeResponse{
		Summary: "Da bạn rất khỏe.",
		Issues: []dto.OnboardingSkinIssue{
			{ID: "acne", Level: "mild", Why: "Nốt trên cằm."},
		},
	}
	viPoorTips := onboardingPhotoQualityTips("vi", true)
	out.PhotoQuality.Sufficient = false
	out.PhotoQuality.Tips = viPoorTips
	applyOnboardingPostVisionScrubAndAlign(out, "vi")
	if len(out.Issues) != 0 {
		t.Fatalf("issues %#v", out.Issues)
	}
	if out.Summary != insufficientPhotoOnboardingSummary("vi", viPoorTips) {
		t.Fatalf("summary %q", out.Summary)
	}
}

func TestApplyPostVisionScrub_InsufficientPhotoEnglish(t *testing.T) {
	t.Parallel()
	out := &dto.OnboardingSkinAnalyzeResponse{
		Summary:       "Your skin looks very smooth with no issues.",
		CoachingNotes: "Your skin is in great shape and ready to go.",
	}
	enPoorTips := onboardingPhotoQualityTips("en", true)
	out.PhotoQuality.Sufficient = false
	out.PhotoQuality.Tips = enPoorTips
	applyOnboardingPostVisionScrubAndAlign(out, "en")
	if out.Summary != insufficientPhotoOnboardingSummary("en", enPoorTips) {
		t.Fatalf("summary %q", out.Summary)
	}
	if !strings.Contains(strings.ToLower(out.CoachingNotes), "clearer photo") {
		t.Fatalf("coaching %q", out.CoachingNotes)
	}
}

func TestApplyPostVisionScrub_InsufficientClearsAllSkinReadFields(t *testing.T) {
	t.Parallel()
	obs := dto.OnboardingSkinObservations{
		OverallSkinType: "oily",
		AcneStatus:      "inflammatory_acne",
	}
	out := &dto.OnboardingSkinAnalyzeResponse{
		SkinTypeGuess:        "oily",
		UndertoneGuess:       "warm",
		Concerns:             []string{"acne", "oily"},
		SuggestedGoal:        "clear_acne",
		BarrierSignal:        "likely_ok",
		Confidence:           0.85,
		VisualObservations:   []string{"Da bóng dầu"},
		CoachingNotes:        "Da bạn rất tốt và sẵn sàng",
		NonDiagnostic:        "Đây chỉ là gợi ý từ ảnh.",
		DetailedObservations: "Trán bóng.",
		MainConcerns:         []string{"mụn viêm"},
		SkinTone:             "medium",
		SeverityLevel:        "moderate",
		PrimaryRegions:       []string{"forehead", "cheeks"},
		ConcernTypes:         []string{"inflammatory_acne"},
		Phase:                "calm_first",
		Summary:              "Da bạn hiện tại rất mịn màng.",
		MorphologyGroup:      "inflammatory_acne",
		GroupConfidence:      "high",
		NeedsMoreInfo:        true,
		ClarifyQuestions:     []string{"Retake?"},
		ModelUsed:            "vision=test",
		SkinObservations:     &obs,
		Issues: []dto.OnboardingSkinIssue{
			{ID: "acne", Level: "marked", Why: "Nhiều nốt."},
		},
		ProductGuidance: []dto.ProductGuidanceItem{
			{Step: "cleanse", NameOrCategory: "gel"},
		},
		ProductSuggestions: []dto.ProductSuggestion{
			{Step: "cleanse", ProductName: "X"},
		},
	}
	out.PhotoQuality.Sufficient = false
	out.PhotoQuality.LimitedReason = PhotoLimitedReasonMakeupFilter
	out.PhotoQuality.Tips = onboardingPhotoQualityTips("vi", true)
	preservedTips := append([]string(nil), out.PhotoQuality.Tips...)
	preservedNonDiag := out.NonDiagnostic
	preservedModel := out.ModelUsed

	applyOnboardingPostVisionScrubAndAlign(out, "vi")
	assertInsufficientOnboardingReadFieldsScrubbed(t, out)
	if out.Summary != insufficientPhotoOnboardingSummary("vi", preservedTips) {
		t.Fatalf("summary %q", out.Summary)
	}
	if out.NonDiagnostic != preservedNonDiag {
		t.Fatalf("non_diagnostic changed")
	}
	if out.ModelUsed != preservedModel {
		t.Fatalf("model_used changed")
	}
	if len(out.PhotoQuality.Tips) != len(preservedTips) || out.PhotoQuality.Tips[0] != preservedTips[0] {
		t.Fatalf("photo_quality tips changed %#v", out.PhotoQuality.Tips)
	}
	if !out.PhotoQuality.Sufficient {
		// still false
	} else {
		t.Fatal("sufficient must stay false")
	}
}

func TestOnboardingVisionMap_PoorPhotoScrubsAfterPostVision(t *testing.T) {
	t.Parallel()
	raw := onboardingVisionRaw{
		PhotoQuality:         "poor",
		Summary:              "Da bạn mịn màng, không có vấn đề.",
		SeverityLevel:        "dense",
		Phase:                "can_add_active",
		ConcernTypes:         []string{"inflammatory_acne", "pih"},
		PrimaryRegions:       []string{"cheeks", "chin"},
		MainConcerns:         []string{"mụn viêm", "thâm"},
		DetailedObservations: "Da khỏe.",
		Issues: []onboardingIssueRaw{
			{ID: "acne", Level: "marked", Why: "Nhiều nốt đỏ."},
		},
		SkinObservations: dto.OnboardingSkinObservations{
			OverallSkinType: "oily",
			AcneStatus:      "inflammatory_acne",
		},
	}
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	applyOnboardingPostVisionScrubAndAlign(&out, "vi")
	assertInsufficientOnboardingReadFieldsScrubbed(t, &out)
	if len(out.ProductGuidance) != 0 || len(out.ProductSuggestions) != 0 {
		t.Fatalf("product fields %#v %#v", out.ProductGuidance, out.ProductSuggestions)
	}
}

func assertInsufficientOnboardingReadFieldsScrubbed(t *testing.T, out *dto.OnboardingSkinAnalyzeResponse) {
	t.Helper()
	if out.SkinObservations != nil {
		t.Fatalf("skin_observations %#v", out.SkinObservations)
	}
	if out.NeedsMoreInfo {
		t.Fatal("needs_more_info must be false")
	}
	for name, sl := range map[string][]string{
		"concerns": out.Concerns, "concern_types": out.ConcernTypes, "primary_regions": out.PrimaryRegions,
		"main_concerns": out.MainConcerns, "visual_observations": out.VisualObservations,
		"clarify_questions": out.ClarifyQuestions,
	} {
		if sl == nil {
			t.Fatalf("%s must be non-nil empty slice", name)
		}
		if len(sl) != 0 {
			t.Fatalf("%s %#v", name, sl)
		}
	}
	if out.Issues == nil || len(out.Issues) != 0 {
		t.Fatalf("issues %#v", out.Issues)
	}
	if out.ProductGuidance == nil || len(out.ProductGuidance) != 0 {
		t.Fatalf("product_guidance %#v", out.ProductGuidance)
	}
	if out.ProductSuggestions == nil || len(out.ProductSuggestions) != 0 {
		t.Fatalf("product_suggestions %#v", out.ProductSuggestions)
	}
	for name, s := range map[string]string{
		"severity_level": out.SeverityLevel, "phase": out.Phase, "detailed_observations": out.DetailedObservations,
		"skin_tone": out.SkinTone, "morphology_group": out.MorphologyGroup, "group_confidence": out.GroupConfidence,
	} {
		if s != "" {
			t.Fatalf("%s %q", name, s)
		}
	}
	if out.SkinTypeGuess != "prefer_not" || out.UndertoneGuess != "prefer_not" || out.SuggestedGoal != "unsure" || out.BarrierSignal != "unclear" {
		t.Fatalf("guesses type=%q undertone=%q goal=%q barrier=%q", out.SkinTypeGuess, out.UndertoneGuess, out.SuggestedGoal, out.BarrierSignal)
	}
	if out.Confidence > 0.4 {
		t.Fatalf("confidence %v", out.Confidence)
	}
}

func TestApplyPostVisionScrub_SufficientEmptyIssuesKeepsAISummary(t *testing.T) {
	t.Parallel()
	aiSummary := "Da bạn hiện tại rất mịn màng và không có dấu hiệu mụn hay kích ứng."
	affirmSummary := "Má có vài nốt mụn nhỏ trên ảnh."
	out := &dto.OnboardingSkinAnalyzeResponse{
		Summary:              aiSummary,
		Issues:               []dto.OnboardingSkinIssue{},
		CoachingNotes:        "da bạn đã sẵn sàng",
		VisualObservations:   []string{"Da mịn"},
		DetailedObservations: "Ổn định.",
	}
	out.PhotoQuality.Sufficient = true
	applyOnboardingPostVisionScrubAndAlign(out, "vi")
	if out.Summary != aiSummary {
		t.Fatalf("negated wording with 0 tiles keeps summary: %q", out.Summary)
	}
	aiNegated := "Da bạn trông khỏe, không có dấu hiệu mụn hay kích ứng."
	out.Summary = aiNegated
	applyOnboardingPostVisionScrubAndAlign(out, "vi")
	if out.Summary != aiNegated {
		t.Fatalf("negated issues with 0 tiles should keep summary: got %q", out.Summary)
	}
	out.Summary = affirmSummary
	applyOnboardingPostVisionScrubAndAlign(out, "vi")
	want := neutralEmptyOnboardingSummary("vi")
	if out.Summary != want {
		t.Fatalf("affirmative issue with no tiles → neutral: got %q want %q", out.Summary, want)
	}
	if out.CoachingNotes == "" {
		t.Fatal("coaching unchanged path")
	}
}

func TestFinalizeOnboardingIssues_SortBeforeCapKeepsMarked(t *testing.T) {
	t.Parallel()
	levels := map[string]string{
		"acne": "mild", "oily": "moderate", "redness": "moderate",
		"dark_spots": "marked", "texture": "marked", "large_pores": "mild",
	}
	order := []string{"acne", "oily", "redness", "dark_spots", "texture", "large_pores"}
	raw := make([]onboardingIssueRaw, len(order))
	for i, id := range order {
		raw[i] = onboardingIssueRaw{ID: id, Level: levels[id], Why: "Vùng rõ trên ảnh."}
	}
	got := finalizeOnboardingIssues(raw, true, "vi", nil)
	if len(got) != 4 {
		t.Fatalf("cap 4: got %d", len(got))
	}
	want := []string{"dark_spots", "texture", "oily", "redness"}
	for i, id := range want {
		if got[i].ID != id {
			t.Fatalf("got %+v want ids %v", got, want)
		}
	}
}

func TestVisionIssueIDsMissingFromList_TextureConcernType(t *testing.T) {
	t.Parallel()
	for _, ct := range []string{"texture", "rough_texture"} {
		missing := visionIssueIDsMissingFromList([]string{ct}, nil, nil)
		if len(missing) != 1 || missing[0] != "texture" {
			t.Fatalf("%s: %v", ct, missing)
		}
	}
}

func TestSortOnboardingIssues_LevelThenUserConcern(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "acne", Level: "mild"},
		{ID: "oily", Level: "moderate"},
		{ID: "redness", Level: "marked"},
	}
	modelOrder := map[string]int{"acne": 0, "oily": 1, "redness": 2}
	sortOnboardingIssues(issues, []string{"acne"}, modelOrder)
	if issues[0].ID != "redness" || issues[1].ID != "oily" || issues[2].ID != "acne" {
		t.Fatalf("order: %+v", issues)
	}
}

func TestAlignSummary_PhraseOverlapThomSauMunKept(t *testing.T) {
	t.Parallel()
	summary := "Da bạn có thâm sau mụn ở hai má, kèm vài nốt mụn nhỏ ở cằm."
	issues := []dto.OnboardingSkinIssue{
		{ID: "dark_spots", Level: "moderate", Why: "x"},
		{ID: "acne", Level: "mild", Why: "x"},
	}
	got := alignOnboardingSummaryWithIssues(summary, issues, "vi", true, nil)
	if got != summary {
		t.Fatalf("keep %q got %q", summary, got)
	}
	wrongOrder := []dto.OnboardingSkinIssue{
		{ID: "acne", Level: "marked", Why: "x"},
		{ID: "dark_spots", Level: "mild", Why: "x"},
	}
	if got2 := alignOnboardingSummaryWithIssues(summary, wrongOrder, "vi", true, nil); got2 == summary {
		t.Fatal("must replace when acne issue is ranked before dark_spots but dark_spots mentioned first")
	}
}

func TestLogOnboardingIssuesAutofilled_EmitsInfo(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	h := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})
	old := slog.Default()
	slog.SetDefault(slog.New(h))
	t.Cleanup(func() { slog.SetDefault(old) })

	logOnboardingIssuesAutofilled(nil, false)
	if buf.Len() != 0 {
		t.Fatalf("unexpected log: %s", buf.String())
	}
	logOnboardingIssuesAutofilled([]string{"dark_spots"}, false)
	if !strings.Contains(buf.String(), "onboarding_issues_autofilled") {
		t.Fatalf("expected info, got %s", buf.String())
	}
}

func TestAlignSummary_MentionOrderOilyBeforeAcne(t *testing.T) {
	t.Parallel()
	summary := "Da bạn có dầu nhiều ở trán và mũi, kèm vài nốt mụn ở cằm."
	oilyFirst := []dto.OnboardingSkinIssue{
		{ID: "oily", Level: "moderate", Why: "x"},
		{ID: "acne", Level: "mild", Why: "x"},
	}
	got := alignOnboardingSummaryWithIssues(summary, oilyFirst, "vi", true, nil)
	if got != summary {
		t.Fatalf("keep oily-first order: %q", got)
	}
	acneFirst := []dto.OnboardingSkinIssue{
		{ID: "acne", Level: "marked", Why: "x"},
		{ID: "oily", Level: "mild", Why: "x"},
	}
	got2 := alignOnboardingSummaryWithIssues(summary, acneFirst, "vi", true, nil)
	if got2 == summary {
		t.Fatal("must replace when issue order disagrees with summary mention order")
	}
}

func TestVisionIssueIDsMissingFromList(t *testing.T) {
	t.Parallel()
	missing := visionIssueIDsMissingFromList(
		[]string{"pih", "large_pores"},
		[]string{"uneven_texture"},
		[]dto.OnboardingSkinIssue{{ID: "acne", Level: "mild", Why: "x"}},
	)
	if len(missing) != 3 {
		t.Fatalf("got %v", missing)
	}
}

func TestMapOnboardingVisionRaw_AutofillsMissingPihSignal(t *testing.T) {
	t.Parallel()
	raw := onboardingVisionRaw{
		PhotoQuality:     "good",
		ConcernTypes:     []string{"pih"},
		Summary:          "Có vài đốm thâm nhẹ trên má.",
		SeverityLevel:    "mild",
		SkinObservations: dto.OnboardingSkinObservations{OverallSkinType: "normal"},
		Issues: []onboardingIssueRaw{{
			ID: "acne", Level: "mild", Why: "Vài nốt đỏ ở cằm.",
		}},
	}
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	if len(out.Issues) != 2 || out.Issues[0].ID != "acne" {
		t.Fatalf("AI acne first: %+v", out.Issues)
	}
	if out.Issues[1].ID != "dark_spots" || !out.Issues[1].AutoFilled {
		t.Fatalf("autofill dark_spots: %+v", out.Issues[1])
	}
}

func TestOnboardingAnalyzeFlow_EmptySummaryNeutralClearPhoto(t *testing.T) {
	t.Parallel()
	raw := onboardingVisionRaw{
		PhotoQuality:     "good",
		Summary:          "",
		SkinObservations: dto.OnboardingSkinObservations{OverallSkinType: "normal"},
		SeverityLevel:    "mild",
	}
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	applyOnboardingPostVisionScrubAndAlign(&out, "vi")
	want := neutralEmptyOnboardingSummary("vi")
	if out.Summary != want {
		t.Fatalf("got %q want %q", out.Summary, want)
	}
}
