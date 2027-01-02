package ai

import (
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func polishIssues(issues *[]dto.OnboardingSkinIssue, locale string, opts ...func(*onboardingUseAvoidPolishParams)) {
	p := onboardingUseAvoidPolishParams{Locale: locale}
	for _, fn := range opts {
		fn(&p)
	}
	polishOnboardingIssuesUseAvoidLists(issues, p)
}

func withSensitive() func(*onboardingUseAvoidPolishParams) {
	return func(p *onboardingUseAvoidPolishParams) { p.SensitiveSkin = true }
}

func withRednessLight() func(*onboardingUseAvoidPolishParams) {
	return func(p *onboardingUseAvoidPolishParams) { p.RednessLight = true }
}

func withSkinType(st string) func(*onboardingUseAvoidPolishParams) {
	return func(p *onboardingUseAvoidPolishParams) { p.SkinType = st }
}

func TestPolishUseAvoid_RemovesBannedAndTopsUp(t *testing.T) {
	t.Parallel()
	banned := []struct {
		kind string
		item string
		use  bool
	}{
		{"acne", "Sản phẩm gây kích ứng", false},
		{"dryness", "Kem dưỡng ẩm", true},
		{"redness", "Sản phẩm làm dịu da", true},
		{"oily", "Sản phẩm dầu", false},
	}
	for _, tc := range banned {
		tc := tc
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			issues := []dto.OnboardingSkinIssue{{
				ID: tc.kind, Level: "mild", Why: "x",
				Use:   []string{},
				Avoid: []string{},
			}}
			if tc.use {
				issues[0].Use = []string{tc.item}
			} else {
				issues[0].Avoid = []string{tc.item}
			}
			polishIssues(&issues, "vi")
			list := issues[0].Avoid
			if tc.use {
				list = issues[0].Use
			}
			if len(list) != maxOnboardingIssueListItems {
				t.Fatalf("list=%v", list)
			}
			for _, s := range list {
				if onboardingIssueListItemIsBanned(s, "vi") {
					t.Fatalf("banned left: %q in %v", s, list)
				}
			}
		})
	}
}

func TestPolishUseAvoid_EveryIssueID_MinTwoEach(t *testing.T) {
	t.Parallel()
	for _, id := range onboardingAutofillCopyIDs {
		id := id
		t.Run(id, func(t *testing.T) {
			t.Parallel()
			issues := []dto.OnboardingSkinIssue{{
				ID: id, Level: "mild", Why: "Ảnh có dấu hiệu.",
				Use:   []string{"Sản phẩm gây kích ứng", "Kem dưỡng ẩm"},
				Avoid: []string{"Sản phẩm làm dịu da", "Sản phẩm dầu"},
			}}
			polishIssues(&issues, "vi")
			if len(issues[0].Use) != maxOnboardingIssueListItems || len(issues[0].Avoid) != maxOnboardingIssueListItems {
				t.Fatalf("use=%v avoid=%v", issues[0].Use, issues[0].Avoid)
			}
			if issues[0].Use == nil || issues[0].Avoid == nil {
				t.Fatal("nil lists")
			}
		})
	}
}

func TestPolishUseAvoid_DarkSpotsUnevenToneRepro(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		locale string
		use0   string
		use1   string
	}{
		{"vi", "vi", "kem chống nắng", "tinh chất niacinamide"},
		{"vi_daily", "vi", "Kem chống nắng", "Tinh chất niacinamide"},
		{"en", "en", "morning sunscreen", "niacinamide serum"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			issues := []dto.OnboardingSkinIssue{
				{ID: "dark_spots", Why: "x", Use: []string{tc.use0, tc.use1}, Avoid: []string{"a", "b"}},
				{ID: "uneven_tone", Why: "y", AutoFilled: true, Use: []string{"kem chống nắng hàng ngày", "kem dưỡng ẩm"}, Avoid: []string{"c", "d"}},
			}
			if tc.locale == "en" {
				issues[1].Use = []string{"Daily sunscreen", "moisturizer"}
			}
			polishIssues(&issues, tc.locale)
			if len(issues[1].Use) < minOnboardingIssueListItems {
				t.Fatalf("uneven_tone use too short: %+v", issues)
			}
			for _, u := range issues[1].Use {
				if strings.EqualFold(strings.TrimSpace(u), "") {
					t.Fatalf("empty item: %+v", issues)
				}
			}
		})
	}
}

func TestDedupeUseAvoid_AcrossTiles_AlcoholAndSunscreen(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "dark_spots", Why: "x", Use: []string{"Kem chống nắng hàng ngày"}, Avoid: []string{"Sản phẩm có cồn"}},
		{ID: "redness", Why: "y", AutoFilled: true, Use: []string{"Kem chống nắng mỗi sáng (giúp thâm không đậm thêm)"}, Avoid: []string{"Sản phẩm chứa cồn mạnh"}},
	}
	polishIssues(&issues, "vi")
	for _, a := range issues[1].Avoid {
		if strings.Contains(strings.ToLower(a), "cồn") {
			t.Fatalf("alcohol dup: %+v", issues)
		}
	}
	for _, u := range issues[1].Use {
		if onboardingIssueListItemsSemanticallyDuplicate(u, issues[0].Use[0]) {
			t.Fatalf("sunscreen dup: %+v", issues)
		}
	}
}

func TestDedupeUseAvoid_AITileKeepsOverAuto(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "acne", Why: "x", Use: []string{"Gel rửa mặt dịu nhẹ"}},
		{ID: "oily", Why: "y", AutoFilled: true, Use: []string{"Gel rửa mặt dịu nhẹ"}},
	}
	polishIssues(&issues, "vi")
	if issues[0].Use[0] != "Gel rửa mặt dịu nhẹ" {
		t.Fatalf("ai: %+v", issues[0])
	}
	if len(issues[1].Use) < minOnboardingIssueListItems {
		t.Fatalf("auto not topped: %+v", issues[1])
	}
	for _, u := range issues[1].Use {
		if strings.EqualFold(u, issues[0].Use[0]) {
			t.Fatalf("duplicate on auto: %+v", issues)
		}
	}
}

func TestPolishUseAvoid_Idempotent(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "dark_spots", Why: "x", Use: []string{"Kem dưỡng ẩm", "Sản phẩm làm dịu da"}, Avoid: []string{"Sản phẩm dầu"}},
		{ID: "acne", Why: "y", AutoFilled: true, Use: []string{"Gel rửa mặt dịu nhẹ"}, Avoid: []string{"Sản phẩm gây kích ứng"}},
	}
	polishIssues(&issues, "vi")
	snap := append([]dto.OnboardingSkinIssue(nil), issues...)
	polishIssues(&issues, "vi")
	if len(snap) != len(issues) {
		t.Fatal("count changed")
	}
	for i := range snap {
		if strings.Join(snap[i].Use, "|") != strings.Join(issues[i].Use, "|") ||
			strings.Join(snap[i].Avoid, "|") != strings.Join(issues[i].Avoid, "|") {
			t.Fatalf("not idempotent tile %d: %+v vs %+v", i, snap[i], issues[i])
		}
	}
}

func TestScrubCoachingNotesSkinType_OilyDryCombo(t *testing.T) {
	t.Parallel()
	got := scrubOnboardingCoachingNotesSkinType("Tóm lại da bạn thuộc loại da hỗn hợp thiên dầu.", "oily", "vi")
	if strings.Contains(got, "thiên dầu") || strings.Contains(got, "hỗn hợp") || !strings.Contains(got, "dầu") {
		t.Fatalf("oily thiên dầu: %q", got)
	}
	gotDry := scrubOnboardingCoachingNotesSkinType("Da hỗn hợp thiên khô trên ảnh.", "dry", "vi")
	if strings.Contains(gotDry, "hỗn hợp") || strings.Contains(gotDry, "thiên") {
		t.Fatalf("dry thiên khô: %q", gotDry)
	}
	gotZone := scrubOnboardingCoachingNotesSkinType("Vùng chữ T da dầu, má khô.", "combo", "vi")
	if gotZone != "Vùng chữ T da dầu, má khô." {
		t.Fatalf("combo zone unchanged: %q", gotZone)
	}
	gotOverall := scrubOnboardingCoachingNotesSkinType("Da bạn là da dầu.", "combo", "vi")
	if gotOverall != "Da bạn là da hỗn hợp." {
		t.Fatalf("combo overall: %q", gotOverall)
	}
	gotIDEM := scrubOnboardingCoachingNotesSkinType(gotOverall, "combo", "vi")
	if gotIDEM != gotOverall {
		t.Fatalf("not idempotent: %q", gotIDEM)
	}
	gotEN := scrubOnboardingCoachingNotesSkinType("You have oily skin on the forehead.", "combo", "en")
	if !strings.Contains(strings.ToLower(gotEN), "combination") {
		t.Fatalf("en combo overall: %q", gotEN)
	}
	gotENOily := scrubOnboardingCoachingNotesSkinType("Oily-leaning combination skin with shine.", "oily", "en")
	if strings.Contains(strings.ToLower(gotENOily), "combination") {
		t.Fatalf("en oily lean: %q", gotENOily)
	}
}

func TestScrubCoachingNotesSkinType_GuardsAndPhrasing(t *testing.T) {
	t.Parallel()
	unchanged := []string{
		"trông như da hỗn hợp",
		"không phải da hỗn hợp mà là da dầu",
		"looks like combination skin",
		"not combination skin but oily skin",
	}
	for _, in := range unchanged {
		loc := "vi"
		st := "oily"
		if strings.Contains(in, "combination") || strings.Contains(in, "looks") {
			loc = "en"
		}
		got := scrubOnboardingCoachingNotesSkinType(in, st, loc)
		if got != in {
			t.Fatalf("should stay %q got %q", in, got)
		}
	}
	got := scrubOnboardingCoachingNotesSkinType("Da bạn đang hỗn hợp.", "oily", "vi")
	if got != "Da bạn là da dầu." {
		t.Fatalf("đang hỗn hợp: %q", got)
	}
	gotThien := scrubOnboardingCoachingNotesSkinType("Da hỗn hợp thiên khô.", "oily", "vi")
	if gotThien != "Da dầu." {
		t.Fatalf("thiên khô oily: %q", gotThien)
	}
	gotEN := scrubOnboardingCoachingNotesSkinType("Your skin is combination skin type today.", "oily", "en")
	if strings.Contains(strings.ToLower(gotEN), "combination") {
		t.Fatalf("en combination skin type: %q", gotEN)
	}
	idem := scrubOnboardingCoachingNotesSkinType(got, "oily", "vi")
	if idem != got {
		t.Fatalf("not idempotent: %q vs %q", idem, got)
	}
}

func TestPolishUseAvoid_NormalizesListItemCasing(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{
		ID: "acne", Level: "mild", Why: "x",
		Use:   []string{"chạm tay lên mặt"},
		Avoid: []string{"nặn mụn"},
	}}
	polishIssues(&issues, "vi")
	if !strings.HasPrefix(issues[0].Use[0], "Ch") || !strings.HasPrefix(issues[0].Avoid[0], "N") {
		t.Fatalf("casing: use=%v avoid=%v", issues[0].Use, issues[0].Avoid)
	}
	snap := append([]dto.OnboardingSkinIssue(nil), issues...)
	polishIssues(&snap, "vi")
	if snap[0].Use[0] != issues[0].Use[0] {
		t.Fatalf("casing not idempotent: %q vs %q", snap[0].Use[0], issues[0].Use[0])
	}
}

func TestOnboardingCoachUserMessage_IncludesFinalSkinTypeRule(t *testing.T) {
	t.Parallel()
	vision := &dto.OnboardingSkinAnalyzeResponse{SkinTypeGuess: "oily"}
	msg := buildOnboardingCoachUserMessage([]byte(`{"summary":"x"}`), "vi", OnboardingCoachUserAnswers{}, vision)
	if !strings.Contains(msg, "Loại da chốt") || !strings.Contains(msg, "CẤM") {
		t.Fatalf("missing skin rule: %q", msg)
	}
}

func TestPolishUseAvoid_EnglishBanned(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{
		ID: "redness", Why: "x",
		Use:   []string{"moisturizer", "Soothing products"},
		Avoid: []string{"irritating products", "oily products"},
	}}
	polishIssues(&issues, "en")
	if len(issues[0].Use) != maxOnboardingIssueListItems || len(issues[0].Avoid) != maxOnboardingIssueListItems {
		t.Fatalf("%+v", issues[0])
	}
}

func TestPolishUseAvoid_SensitiveReplacesStrongActives(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{
		ID: "acne", Why: "x",
		Use:   []string{"Gel rửa mặt có BHA", "Tinh chất retinol buổi tối"},
		Avoid: []string{"a", "b"},
	}}
	polishIssues(&issues, "vi", withSensitive())
	for _, u := range issues[0].Use {
		if onboardingIssueListItemIsStrongActive(u, "vi") {
			t.Fatalf("strong active left: %v", issues[0].Use)
		}
	}
	if len(issues[0].Use) < minOnboardingIssueListItems {
		t.Fatalf("too few after sensitive scrub: %v", issues[0].Use)
	}
}

func TestPolishUseAvoid_RetinolPregnancyNote_NonSensitive(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{
		ID: "fine_lines", Why: "x",
		Use:   []string{"Kem dưỡng có retinol nhẹ, dùng buổi tối"},
		Avoid: []string{"a", "b"},
	}}
	polishIssues(&issues, "vi")
	if !strings.Contains(strings.ToLower(issues[0].Use[0]), "mang thai") {
		t.Fatalf("missing pregnancy note: %q", issues[0].Use[0])
	}
	issuesEN := []dto.OnboardingSkinIssue{{
		ID: "fine_lines", Why: "x",
		Use:   []string{"Light retinol night cream"},
		Avoid: []string{"a", "b"},
	}}
	polishIssues(&issuesEN, "en")
	if !strings.Contains(strings.ToLower(issuesEN[0].Use[0]), "pregnancy") {
		t.Fatalf("missing en pregnancy note: %q", issuesEN[0].Use[0])
	}
}

func TestPolishUseAvoid_SingleExfoliantAcidPerTile(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{
		ID: "texture", Why: "x",
		Use: []string{
			"Nước cân bằng hoặc tinh chất BHA nhẹ",
			"Tinh chất AHA glycolic nhẹ",
		},
		Avoid: []string{"a", "b"},
	}}
	polishIssues(&issues, "vi")
	if countExfoliantAcids(issues[0].Use) > 1 {
		t.Fatalf("both acids on tile: %v", issues[0].Use)
	}
}

func TestOnboardingIssueList_AlcoholDedupeKey(t *testing.T) {
	t.Parallel()
	pairs := [][2]string{
		{"Sản phẩm có cồn", "Có cồn"},
		{"Chứa cồn mạnh", "Cồn mạnh"},
		{"Products with alcohol", "Strong alcohol toners"},
	}
	for _, p := range pairs {
		if !onboardingIssueListItemsSemanticallyDuplicate(p[0], p[1]) {
			t.Fatalf("alcohol not dup: %q vs %q", p[0], p[1])
		}
	}
}

func TestScrubCoachingNotesSkinType_GuardOnlyImmediateClause_VI(t *testing.T) {
	t.Parallel()
	in := "Lỗ chân lông trông như to hơn. Da bạn là da hỗn hợp."
	got := scrubOnboardingCoachingNotesSkinType(in, "oily", "vi")
	if got != "Lỗ chân lông trông như to hơn. Da bạn là da dầu." {
		t.Fatalf("got %q", got)
	}
}

func TestScrubCoachingNotesSkinType_GuardOnlyImmediateClause_EN(t *testing.T) {
	t.Parallel()
	in := "It does not look red. Your skin is combination."
	got := scrubOnboardingCoachingNotesSkinType(in, "oily", "en")
	if strings.Contains(strings.ToLower(got), "combination") {
		t.Fatalf("got %q", got)
	}
}

func TestScrubCoachingNotesSkinType_ThienStripOnlyAfterReplace(t *testing.T) {
	t.Parallel()
	zone := "Vùng chữ T thiên dầu. Da bạn là da hỗn hợp thiên khô."
	got := scrubOnboardingCoachingNotesSkinType(zone, "oily", "vi")
	want := "Vùng chữ T thiên dầu. Da bạn là da dầu."
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	unchanged := scrubOnboardingCoachingNotesSkinType("trông như da hỗn hợp thiên khô", "oily", "vi")
	if unchanged != "trông như da hỗn hợp thiên khô" {
		t.Fatalf("blocked phrase changed: %q", unchanged)
	}
}

func TestScrubCoachingNotesSkinType_ThuocLoaiGrammar(t *testing.T) {
	t.Parallel()
	got := scrubOnboardingCoachingNotesSkinType("Da bạn thuộc loại hỗn hợp.", "oily", "vi")
	if got != "Da bạn thuộc loại da dầu." {
		t.Fatalf("thuộc loại: %q", got)
	}
}

func TestPolishUseAvoid_SingleAcidAfterTopUp(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{
		ID: "texture", Why: "x",
		Use:   []string{"Tẩy da chết AHA nhẹ", "BHA 2%"},
		Avoid: []string{"a", "b"},
	}}
	polishIssues(&issues, "vi")
	if len(issues[0].Use) != maxOnboardingIssueListItems {
		t.Fatalf("len=%d use=%v", len(issues[0].Use), issues[0].Use)
	}
	if onboardingIssueListHasExfoliantAcid(issues[0].Use) && countExfoliantAcids(issues[0].Use) > 1 {
		t.Fatalf("two acids: %v", issues[0].Use)
	}
}

func countExfoliantAcids(items []string) int {
	n := 0
	for _, it := range items {
		if onboardingIssueListItemIsExfoliantAcid(it) {
			n++
		}
	}
	return n
}

func TestPolishUseAvoid_SensitiveNoStrongActiveAfterFinalize(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "texture", Why: "x", Use: []string{"BHA nhẹ", "Retinol nồng độ thấp"}, Avoid: []string{"a", "b"}},
		{ID: "acne", Why: "y", Use: []string{"Kem dưỡng có ceramide", "Sữa rửa mặt dịu nhẹ không hương liệu"}, Avoid: []string{"c", "d"}},
		{ID: "redness", Why: "z", Use: []string{"Retinol"}, Avoid: []string{"e", "f"}},
	}
	polishIssues(&issues, "vi", withSensitive())
	for _, iss := range issues {
		for _, u := range iss.Use {
			if onboardingIssueListItemIsStrongActive(u, "vi") {
				t.Fatalf("issue %q strong active %q in %v", iss.ID, u, iss.Use)
			}
		}
	}
	useSet := map[string][]string{}
	for _, iss := range issues {
		for _, u := range iss.Use {
			useSet[u] = append(useSet[u], iss.ID)
		}
	}
	for item, ids := range useSet {
		if len(ids) > 1 {
			t.Fatalf("duplicate %q on tiles %v", item, ids)
		}
	}
}

func TestPolishUseAvoid_RetinolSingleItemAndNoteAfterTopUp(t *testing.T) {
	t.Parallel()
	for _, locale := range []string{"vi", "en"} {
		locale := locale
		t.Run(locale, func(t *testing.T) {
			t.Parallel()
			issues := []dto.OnboardingSkinIssue{{
				ID: "fine_lines", Why: "x",
				Use:   []string{"Retinol nồng độ thấp"},
				Avoid: []string{"a", "b"},
			}}
			if locale == "en" {
				issues[0].Use = []string{"light retinol serum"}
			}
			polishIssues(&issues, locale)
			if countRetinolItems(issues[0].Use) > 1 {
				t.Fatalf("multiple retinol: %v", issues[0].Use)
			}
			for _, u := range issues[0].Use {
				if onboardingIssueListItemRunes(u) > maxOnboardingIssueItemRunes {
					t.Fatalf("too long: %q (%d)", u, onboardingIssueListItemRunes(u))
				}
				if onboardingIssueListItemIsRetinol(u) && !onboardingListItemHasRetinolPregnancyCaveat(u) {
					t.Fatalf("retinol missing pregnancy caveat: %q", u)
				}
			}
			snap := append([]dto.OnboardingSkinIssue(nil), issues...)
			polishIssues(&snap, locale)
			if strings.Join(snap[0].Use, "|") != strings.Join(issues[0].Use, "|") {
				t.Fatalf("not idempotent: %v vs %v", snap[0].Use, issues[0].Use)
			}
		})
	}
}

func TestScrubCoachingNotesSkinType_LaHopKhongDa(t *testing.T) {
	t.Parallel()
	gotOily := scrubOnboardingCoachingNotesSkinType("Da bạn là hỗn hợp, vùng T bóng.", "oily", "vi")
	if gotOily != "Da bạn là da dầu, vùng T bóng." {
		t.Fatalf("oily: %q", gotOily)
	}
	gotDry := scrubOnboardingCoachingNotesSkinType("Da bạn là hỗn hợp.", "dry", "vi")
	if gotDry != "Da bạn là da khô." {
		t.Fatalf("dry: %q", gotDry)
	}
}

func TestPolishUseAvoid_RednessLight_Invariant_Property(t *testing.T) {
	t.Parallel()
	for _, locale := range []string{"vi", "en"} {
		for seed := 0; seed < 20; seed++ {
			issues := randomOnboardingIssuesForSensitivePolish(seed, locale, poolForLocale(locale))
			issues = append(issues, dto.OnboardingSkinIssue{ID: "redness", Why: "x", Use: []string{"a", "b"}, Avoid: []string{"c", "d"}})
			p := onboardingUseAvoidPolishParams{Locale: locale, RednessLight: true}
			polishOnboardingIssuesUseAvoidLists(&issues, p)
			assertOnboardingSensitivePolishInvariants(t, issues, locale, p)
		}
	}
}

func poolForLocale(locale string) []string {
	if locale == "en" {
		return []string{"low-strength BHA", "retinol serum", "glycolic AHA", "moisturizer", "cleanser"}
	}
	return []string{"BHA nhẹ", "Retinol", "AHA nhẹ", "Kem dưỡng có ceramide", "Sữa rửa mặt dịu"}
}

func TestPolishUseAvoid_SensitiveFinalInvariant_Property(t *testing.T) {
	t.Parallel()
	for _, locale := range []string{"vi", "en"} {
		pool := poolForLocale(locale)
		for seed := 0; seed < 40; seed++ {
			issues := randomOnboardingIssuesForSensitivePolish(seed, locale, pool)
			p := onboardingUseAvoidPolishParams{Locale: locale, SensitiveSkin: true}
			polishOnboardingIssuesUseAvoidLists(&issues, p)
			assertOnboardingSensitivePolishInvariants(t, issues, locale, p)
		}
	}
}

func randomOnboardingIssuesForSensitivePolish(seed int, locale string, pool []string) []dto.OnboardingSkinIssue {
	ids := onboardingAutofillCopyIDs
	n := 1 + seed%(len(ids))
	if n > 4 {
		n = 4
	}
	var issues []dto.OnboardingSkinIssue
	for j := 0; j < n; j++ {
		id := ids[(seed+j*3)%len(ids)]
		u0 := pool[(seed+j*5)%len(pool)]
		u1 := pool[(seed+j*7+1)%len(pool)]
		_, _, avoid := autofillCopyForIssue(id, locale)
		if len(avoid) < 2 {
			avoid = []string{"placeholder avoid a", "placeholder avoid b"}
		} else {
			avoid = avoid[:2]
		}
		issues = append(issues, dto.OnboardingSkinIssue{
			ID: id, Why: "x",
			AutoFilled: (seed+j)%2 == 0,
			Use:        []string{u0, u1},
			Avoid:      avoid,
		})
	}
	return issues
}

func expectedPolishedUse(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = capitalizeOnboardingIssueListItem(s)
	}
	return out
}

func TestPolishUseAvoid_AcneAIUsePreserved_Table(t *testing.T) {
	t.Parallel()
	type mode struct {
		name string
		opts []func(*onboardingUseAvoidPolishParams)
	}
	modes := []mode{
		{"normal", nil},
		{"redness_light", []func(*onboardingUseAvoidPolishParams){withRednessLight()}},
		{"sensitive", []func(*onboardingUseAvoidPolishParams){withSensitive()}},
	}
	cases := []struct {
		name          string
		locale        string
		use           []string
		skipSensitive bool
	}{
		{"vi_gel_diu", "vi", []string{"Gel rửa mặt dịu nhẹ", "Kem dưỡng không dầu"}, false},
		{"vi_bha_spot", "vi", []string{"Gel chấm mụn có BHA nồng độ thấp (giảm sưng mụn)", "Kem dưỡng ẩm dạng gel"}, true},
		{"vi_sua_kem", "vi", []string{"Sữa rửa mặt dịu nhẹ", "Kem dưỡng phục hồi"}, false},
		{"en_gentle", "en", []string{"Gentle low-foam gel cleanser", "Oil-free gel moisturizer"}, false},
	}
	for _, tc := range cases {
		for _, m := range modes {
			if tc.skipSensitive && (m.name == "sensitive" || m.name == "redness_light") {
				continue
			}
			tc, m := tc, m
			t.Run(tc.name+"_"+m.name, func(t *testing.T) {
				t.Parallel()
				issues := []dto.OnboardingSkinIssue{{
					ID: "acne", Why: "x",
					Use:   append([]string(nil), tc.use...),
					Avoid: []string{"Chạm tay lên mặt", "Nặn mụn khi nốt còn đỏ"},
				}}
				if tc.locale == "en" {
					issues[0].Avoid = []string{"Touching your face often", "Squeezing spots while they are red"}
				}
				polishIssues(&issues, tc.locale, m.opts...)
				want := expectedPolishedUse(tc.use)
				if len(issues[0].Use) != len(want) {
					t.Fatalf("use=%v want len %d", issues[0].Use, len(want))
				}
				for i := range want {
					if issues[0].Use[i] != want[i] {
						t.Fatalf("use[%d]=%q want %q (full %v)", i, issues[0].Use[i], want[i], issues[0].Use)
					}
				}
			})
		}
	}
}

func TestPolishUseAvoid_AcneEmptyTopUp_TreatmentPlusGentle(t *testing.T) {
	t.Parallel()
	modes := []struct {
		name      string
		sensitive bool
		wantTreat string
		locale    string
	}{
		{"vi_normal", false, "Gel rửa mặt có BHA (giúp thông thoáng lỗ chân lông)", "vi"},
		{"en_normal", false, "BHA gel cleanser (helps clear pores)", "en"},
		{"vi_sensitive", true, "Gel azelaic acid nhẹ (giảm mụn và đỏ)", "vi"},
		{"en_sensitive", true, "Gentle azelaic acid gel (calms spots and redness)", "en"},
	}
	for _, m := range modes {
		m := m
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			issues := []dto.OnboardingSkinIssue{{
				ID: "acne", Why: "x", Use: []string{}, Avoid: []string{"a", "b"},
			}}
			opts := []func(*onboardingUseAvoidPolishParams){}
			if m.sensitive {
				opts = append(opts, withSensitive())
			}
			polishIssues(&issues, m.locale, opts...)
			if len(issues[0].Use) != 2 {
				t.Fatalf("use=%v", issues[0].Use)
			}
			if !onboardingIssueListItemIsAcneTreatment(issues[0].Use[0]) &&
				!onboardingIssueListItemIsAcneTreatment(issues[0].Use[1]) {
				t.Fatalf("missing treatment: %v", issues[0].Use)
			}
			hasPreferred := false
			for _, u := range issues[0].Use {
				if strings.EqualFold(u, capitalizeOnboardingIssueListItem(m.wantTreat)) ||
					onboardingIssueListItemsSemanticallyDuplicate(u, m.wantTreat) {
					hasPreferred = true
				}
			}
			if !hasPreferred {
				t.Fatalf("want preferred treatment %q in %v", m.wantTreat, issues[0].Use)
			}
			nTreat := 0
			nCleanser := 0
			for _, u := range issues[0].Use {
				if onboardingIssueListItemIsAcneTreatment(u) {
					nTreat++
				}
				if onboardingIssueListItemIsCleanser(u) {
					nCleanser++
				}
			}
			if nTreat != 1 {
				t.Fatalf("want 1 treatment got %d: %v", nTreat, issues[0].Use)
			}
			if nCleanser >= 2 {
				t.Fatalf("want treatment cleanser + moisturizer, got two cleansers: %v", issues[0].Use)
			}
			if onboardingIssueListItemIsCleanser(m.wantTreat) {
				hasMoist := false
				for _, u := range issues[0].Use {
					if onboardingIssueListItemIsCleanser(u) {
						continue
					}
					if strings.Contains(onboardingIssueListMatchKey(u), "duong") ||
						strings.Contains(onboardingIssueListMatchKey(u), "moisturizer") {
						hasMoist = true
					}
				}
				if !hasMoist {
					t.Fatalf("want non-cleanser moisturizer in %v", issues[0].Use)
				}
			}
		})
	}
}

func TestPolishUseAvoid_RednessLight_DropsRetinolOnNonAcne(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "texture", Why: "x", Use: []string{"Retinol nồng độ thấp", "Tẩy da chết AHA nhẹ"}, Avoid: []string{"a", "b"}},
		{ID: "redness", Why: "y", Use: []string{"z", "w"}, Avoid: []string{"c", "d"}},
	}
	polishIssues(&issues, "vi", withRednessLight())
	for _, u := range issues[0].Use {
		if onboardingIssueListItemIsRetinol(u) || strings.Contains(strings.ToLower(u), "aha") {
			t.Fatalf("should drop retinol/aha on texture: %v", issues[0].Use)
		}
	}
}

func TestOnboardingRetinolPregnancyCaveat_IndependentOfSchedule(t *testing.T) {
	t.Parallel()
	item := onboardingEnsureRetinolPregnancyNote("Kem retinol nhẹ buổi tối (2–3 tối mỗi tuần)", "vi")
	if !onboardingListItemHasRetinolPregnancyCaveat(item) {
		t.Fatalf("should append pregnancy: %q", item)
	}
	idem := onboardingEnsureRetinolPregnancyNote(item, "vi")
	if idem != item {
		t.Fatalf("not idempotent: %q vs %q", idem, item)
	}
	if onboardingListItemHasRetinolPregnancyCaveat("chỉ dùng 2–3 tối mỗi tuần") {
		t.Fatal("schedule alone must not count as full caveat")
	}
	got := onboardingEnsureRetinolPregnancyNote("Retinol nhẹ 2–3 tối mỗi tuần", "vi")
	want := "Retinol nhẹ 2–3 tối mỗi tuần (không dùng khi mang thai)"
	if got != want {
		t.Fatalf("schedule duplicate: got %q want %q", got, want)
	}
	if onboardingIssueListItemRunes(got) > maxOnboardingIssueItemRunes {
		t.Fatalf("too long: %d", onboardingIssueListItemRunes(got))
	}
	if onboardingEnsureRetinolPregnancyNote(got, "vi") != got {
		t.Fatal("not idempotent after schedule-only suffix")
	}
}

func TestPolishUseAvoid_Photo13_OilyAcneGelCleansersDistinct(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "oily", Why: "x", Use: []string{"gel rửa mặt kiểm soát dầu", "kem dưỡng ẩm nhẹ"}, Avoid: []string{"a", "b"}},
		{ID: "acne", Why: "y", Use: []string{"gel rửa mặt dịu nhẹ", "kem dưỡng không gây bít tắc"}, Avoid: []string{"c", "d"}},
	}
	polishIssues(&issues, "vi")
	want := expectedPolishedUse([]string{"gel rửa mặt dịu nhẹ", "kem dưỡng không gây bít tắc"})
	if issues[1].Use[0] != want[0] || issues[1].Use[1] != want[1] {
		t.Fatalf("acne=%v want %v", issues[1].Use, want)
	}
}

func TestScrubCoachingNotesSkinType_NegationWithLaUnchanged(t *testing.T) {
	t.Parallel()
	unchangedVI := []string{
		"không phải là da hỗn hợp",
		"không hẳn là hỗn hợp",
		"chẳng phải là da hỗn hợp",
		"tưởng là da hỗn hợp",
		"nghĩ là hỗn hợp",
		"cho là da hỗn hợp",
		"chả phải là da hỗn hợp",
		"hổng phải hỗn hợp",
		"đâu phải là hỗn hợp",
		"không được gọi là da hỗn hợp",
	}
	for _, in := range unchangedVI {
		got := scrubOnboardingCoachingNotesSkinType(in, "oily", "vi")
		if got != in {
			t.Fatalf("changed %q -> %q", in, got)
		}
	}
	gotPos := scrubOnboardingCoachingNotesSkinType("Da bạn là da hỗn hợp.", "oily", "vi")
	if gotPos != "Da bạn là da dầu." {
		t.Fatalf("positive control: %q", gotPos)
	}
	if gotEN := scrubOnboardingCoachingNotesSkinType("You do not have combination skin.", "oily", "en"); gotEN != "You do not have combination skin." {
		t.Fatalf("en negation changed: %q", gotEN)
	}
}

func TestScrubCoachingNotesSkinType_ThienCommaAfterReplace(t *testing.T) {
	t.Parallel()
	got := scrubOnboardingCoachingNotesSkinType("Da hỗn hợp, thiên dầu.", "oily", "vi")
	if got != "Da dầu." {
		t.Fatalf("got %q", got)
	}
	idem := scrubOnboardingCoachingNotesSkinType(got, "oily", "vi")
	if idem != got {
		t.Fatalf("not idempotent: %q", idem)
	}
}

func TestPolishUseAvoid_SensitiveNoCrossTileDuplicateUse(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{
		{ID: "texture", Why: "x", Use: []string{"BHA nhẹ", "Retinol nồng độ thấp"}, Avoid: []string{"a", "b"}},
		{ID: "acne", Why: "y", Use: []string{"Kem dưỡng có ceramide", "Sữa rửa mặt dịu nhẹ không hương liệu"}, Avoid: []string{"c", "d"}},
	}
	polishIssues(&issues, "vi", withSensitive())
	if len(issues[0].Use) != maxOnboardingIssueListItems || len(issues[1].Use) != maxOnboardingIssueListItems {
		t.Fatalf("%+v", issues)
	}
	if strings.Join(issues[0].Use, "|") == strings.Join(issues[1].Use, "|") {
		t.Fatalf("identical use lists: %+v", issues)
	}
}

func TestOnboardingIssueList_DifferentGelCleansersNotDuplicates(t *testing.T) {
	t.Parallel()
	a := "gel rửa mặt kiểm soát dầu"
	b := "gel rửa mặt dịu nhẹ"
	if onboardingIssueListItemsSemanticallyDuplicate(a, b) {
		t.Fatal("different gel cleansers must not merge")
	}
}
