package ai

import (
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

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
			polishOnboardingIssuesUseAvoidLists(&issues, "vi")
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
			polishOnboardingIssuesUseAvoidLists(&issues, "vi")
			if len(issues[0].Use) != maxOnboardingIssueListItems || len(issues[0].Avoid) != maxOnboardingIssueListItems {
				t.Fatalf("use=%v avoid=%v", issues[0].Use, issues[0].Avoid)
			}
			if issues[0].Use == nil || issues[0].Avoid == nil {
				t.Fatal("nil lists")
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
	polishOnboardingIssuesUseAvoidLists(&issues, "vi")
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
	polishOnboardingIssuesUseAvoidLists(&issues, "vi")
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
	polishOnboardingIssuesUseAvoidLists(&issues, "vi")
	snap := append([]dto.OnboardingSkinIssue(nil), issues...)
	polishOnboardingIssuesUseAvoidLists(&issues, "vi")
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
	if strings.Contains(got, "thiên dầu") || strings.Contains(got, "hỗn hợp") || !strings.Contains(got, "loại da dầu") {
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

func TestPolishUseAvoid_NormalizesListItemCasing(t *testing.T) {
	t.Parallel()
	issues := []dto.OnboardingSkinIssue{{
		ID: "acne", Level: "mild", Why: "x",
		Use:   []string{"chạm tay lên mặt"},
		Avoid: []string{"nặn mụn"},
	}}
	polishOnboardingIssuesUseAvoidLists(&issues, "vi")
	if !strings.HasPrefix(issues[0].Use[0], "Ch") || !strings.HasPrefix(issues[0].Avoid[0], "N") {
		t.Fatalf("casing: use=%v avoid=%v", issues[0].Use, issues[0].Avoid)
	}
	if strings.Contains(issues[0].Use[0], "BHA") || strings.Contains(strings.ToUpper(issues[0].Use[1]), "BHA") {
		// second item from table may include BHA mid-string unchanged
	}
	snap := append([]dto.OnboardingSkinIssue(nil), issues...)
	polishOnboardingIssuesUseAvoidLists(&snap, "vi")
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
	polishOnboardingIssuesUseAvoidLists(&issues, "en")
	if len(issues[0].Use) != maxOnboardingIssueListItems || len(issues[0].Avoid) != maxOnboardingIssueListItems {
		t.Fatalf("%+v", issues[0])
	}
}
