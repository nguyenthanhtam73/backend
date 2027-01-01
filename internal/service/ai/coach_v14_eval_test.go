package ai

import (
	"strings"
	"testing"
)

func TestCoachPrompt_v32_WarmBuddyTone(t *testing.T) {
	for _, skill := range []string{"beginner", "intermediate"} {
		t.Run(skill, func(t *testing.T) {
			p := GetCoachPrompt(skill)
			mustContain(t, p, "tao / mày")
			mustContain(t, p, "1–2 lần")
			mustContain(t, p, "da hỗn hợp")
			mustContain(t, p, "da dễ nổi mụn")
			mustContain(t, p, "tối đa 4 ý")
			mustContain(t, p, "KHÔNG chép nguyên văn")
			mustContain(t, p, "sản phẩm nhẹ nhàng")
			if skill == "beginner" {
				mustContain(t, p, "nhẹ tay hơn")
			}
			if skill == "intermediate" {
				mustContain(t, p, "routine_hints 3–4")
			}
		})
	}
}

func TestCoachPromptVersion_v32(t *testing.T) {
	if CoachDailyPromptVersion < 32 {
		t.Fatalf("expected CoachDailyPromptVersion >= 32, got %d", CoachDailyPromptVersion)
	}
}

func TestCoachPromptVersion_v33(t *testing.T) {
	if CoachDailyPromptVersion < 33 {
		t.Fatalf("expected CoachDailyPromptVersion >= 33, got %d", CoachDailyPromptVersion)
	}
}

func TestCoachPromptVersion_v34(t *testing.T) {
	if CoachDailyPromptVersion < 34 {
		t.Fatalf("expected CoachDailyPromptVersion >= 34, got %d", CoachDailyPromptVersion)
	}
}

func TestCoachPromptVersion_v38(t *testing.T) {
	if CoachDailyPromptVersion != 38 {
		t.Fatalf("expected CoachDailyPromptVersion == 38, got %d", CoachDailyPromptVersion)
	}
	web := GetCoachPrompt("intermediate")
	for _, frag := range []string{
		"khoảng **1–2 lần**", "da hôm nay", "hai bên má", "làn da",
		"PHẢI xưng «mày» đúng một lần",
		"Hôm nay má trái của mày đang nổi khá nhiều mụn đỏ, thương ghê.",
		"(hạt nhỏ trắng dưới da)",
		"đó là mụn ẩn hoặc milia",
		"chưa rõ ràng",
		"Notes chỉ có má thì CẤM viết «Trán…» hay «vùng cằm».",
		"Lần đầu soi nên tao chỉ dựa vào ảnh hôm nay thôi nha.",
	} {
		if !strings.Contains(web, frag) {
			t.Fatalf("web prompt missing %q", frag)
		}
	}
	if strings.Count(web, "da mình") != 1 || !strings.Contains(web, "CẤM «da mình»") {
		t.Fatal("web prompt must forbid da mình and not suggest it")
	}
	webRetry := coachOutputRetryPromptForVoice("", "", 1, "")
	const wantRetry = "- MUST open situation_analysis with something visible and say «mày» exactly once in that first sentence, e.g. \"Hôm nay má trái của mày …\" OR \"Hôm nay vùng … của mày …\". No swearing, no sarcasm."
	if !strings.Contains(webRetry, wantRetry) {
		t.Fatalf("web retry %q", webRetry)
	}
	androidRetry := coachOutputRetryPromptForVoice("", "", 1, "android")
	if !strings.Contains(androidRetry, "- MUST open situation_analysis with \"Mình thấy hôm nay…\"") {
		t.Fatal("android retry opener changed")
	}
	android := GetCoachPromptForClient("intermediate", "android")
	if strings.Contains(android, "làn da") || strings.Contains(android, "khoảng **1–2 lần**") {
		t.Fatal("android prompt picked up the web mày-count rule")
	}
	if strings.Contains(android, "Lần đầu soi nên tao chỉ dựa vào ảnh hôm nay thôi nha.") || strings.Contains(android, "Notes chỉ có má") {
		t.Fatal("android prompt picked up the web v38 lines")
	}
}

func TestCoachPrompt_v31_BansTechnicalCopy(t *testing.T) {
	if CoachDailyPromptVersion < 31 {
		t.Fatalf("prompt version = %d, want at least 31", CoachDailyPromptVersion)
	}
	for _, p := range []string{
		GetCoachPrompt("beginner"),
		GetCoachPrompt("intermediate"),
		GetCoachPromptForClient("beginner", "android"),
		CoachOutputJSONSchemaBlock,
		coachOutputJSONSchemaBlockAndroid,
		CheckInDetailJSONFields,
	} {
		if !strings.Contains(p, `NEVER write the word "score"`) {
			t.Fatal("prompt or schema lost the score ban")
		}
		if !strings.Contains(p, "0,78") || !strings.Contains(p, "situation_analysis") {
			t.Fatal("prompt or schema lost the decimal or field-name ban")
		}
	}
	if strings.Contains(CheckInDetailJSONFields, "why the overall score is where it is") {
		t.Fatal("gauge-reason instructions still ask the model to explain the score")
	}
	if !strings.Contains(GetCoachPrompt("intermediate"), "tao / mày") {
		t.Fatal("web voice changed")
	}
	if strings.Contains(GetCoachPromptForClient("intermediate", "android"), "Đm da mày") {
		t.Fatal("android voice changed")
	}
}

func TestCoachPrompt_v28_PhotoEvidenceUncertainty(t *testing.T) {
	p := GetCoachPrompt("intermediate")
	mustContain(t, p, "PHOTO_EVIDENCE")
	mustContain(t, p, "skip")
	mustContain(t, p, "limited")
	mustContain(t, p, "BẮT BUỘC nói chưa chắc")
	mustContain(t, p, "nói thẳng")
}

// TestCoachPrompt_v22_BrevityRules pins the tightened output limits so a future
// prompt tweak can't silently undo the latency-driven brevity constraints.
func TestCoachPrompt_v22_BrevityRules(t *testing.T) {
	p := GetCoachPrompt("intermediate")
	mustContain(t, p, "BREVITY")
	mustContain(t, p, "improvements 2–3")
	mustContain(t, p, "care_suggestions")
	mustContain(t, p, "routine_hints 3–4")
}

// TestCoachPrompt_v23_PlainLanguageRules pins the v23 plain-language section so the
// English-jargon ban + Vietnamese translations can't be silently dropped later.
func TestCoachPrompt_v23_PlainLanguageRules(t *testing.T) {
	for _, skill := range []string{"beginner", "intermediate"} {
		p := GetCoachPrompt(skill)
		mustContain(t, p, "Quy tắc ngôn ngữ")
		mustContain(t, p, "jawline")
		mustContain(t, p, "vùng hàm")
		mustContain(t, p, "lớp bảo vệ da")
		mustContain(t, p, "bề mặt da")
	}
}

func TestMaxCoachValidationRetries_v20(t *testing.T) {
	if MaxCoachValidationRetries != 0 {
		t.Fatalf("expected MaxCoachValidationRetries == 0, got %d", MaxCoachValidationRetries)
	}
}

func TestMinVisionDetailCitations_v20(t *testing.T) {
	if MinVisionDetailCitations != 4 {
		t.Fatalf("expected MinVisionDetailCitations == 4, got %d", MinVisionDetailCitations)
	}
	sixCues := `{"visible_observations":["má trái đỏ","má phải thâm","trán bóng","cằm sần","mũi lỗ chân lông","mắt khô"]}`
	if RequiredVisionDetailCitations(sixCues) != 4 {
		t.Fatalf("required citations should cap at %d, got %d", MinVisionDetailCitations, RequiredVisionDetailCitations(sixCues))
	}
}

func TestScoreCoachNaturalness(t *testing.T) {
	natural := &CoachStructuredOutput{
		Strengths:         []string{"Bạn chụp cận vùng má rất rõ — bạn đang làm khá tốt rồi đó."},
		SituationAnalysis: "Mày thấy hôm nay vùng má trái có lỗ chân lông to, 2 chấm thâm nhỏ, da hồng nhẹ và texture sần — so với lần trước bạn cũng ghi má hồng.",
		Improvements: []struct {
			Tip string `json:"tip"`
			Why string `json:"why"`
		}{{Tip: "Tối: rửa mặt dịu vùng má trái, thoa kem dưỡng ẩm quanh gò má."}},
		SummaryNotes: "Mai chụp cùng góc cận má nhé — mình tin bạn sẽ thấy da dịu hơn.",
	}
	score := ScoreCoachNaturalness(natural)
	if !score.HasConversationalOpener || !outputHasRequiredVisionOpener(natural) {
		t.Fatal("expected required vision opener")
	}
}

func TestScoreCoachBucaTone(t *testing.T) {
	buca := &CoachStructuredOutput{
		Strengths:         []string{"Chụp ảnh rõ vl, cố lên con — đáng khen."},
		SituationAnalysis: "Mày thấy hôm nay T-zone bóng dầu, cằm 4 nốt đỏ, lỗ chân lông to mũi — trông hơi thảm nhưng đỡ tệ.",
		SummaryNotes:      "Mai chụp lại nhé con ơi, mình tin mày.",
	}
	res := ScoreCoachBucaTone(buca)
	if res.MarkerCount < 3 {
		t.Fatalf("expected ≥3 buca markers, got %d (%v)", res.MarkerCount, res.HitMarkers)
	}
}

func TestOutputHasBannedGenericLabels(t *testing.T) {
	for _, phrase := range []string{
		"da hỗn hợp",
		"da dễ nổi mụn",
		"dễ nổi mụn",
	} {
		if !outputHasBannedGenericLabels(phrase) {
			t.Fatalf("expected banned phrase detection for %q", phrase)
		}
	}
	vague := &CoachStructuredOutput{
		Improvements: []struct {
			Tip string `json:"tip"`
			Why string `json:"why"`
		}{{Tip: "Dùng sản phẩm nhẹ nhàng thôi."}},
	}
	if !outputHasVagueTipPhrases(vague) {
		t.Fatal("expected vague tip detection for sản phẩm nhẹ nhàng")
	}
}

func TestOutputHasRequiredVisionOpener(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		{"Mày thấy hôm nay má trái hơi đỏ.", true},
		{"Đm da mày hôm nay T-zone bóng dầu vl.", true},
		{"Cái vùng cằm này hôm nay đỏ rực vl.", true},
		{"Trên ảnh tao thấy vùng má gần tai sần nhẹ.", true},
		{"Mình thấy hôm nay má trái hơi đỏ.", true},
		{"Trên ảnh mình thấy vùng má gần tai sần nhẹ.", true},
		{"Có 3 nốt mụn ở cằm.", true},
		{"Da bạn hôm nay ổn.", false},
	}
	for _, tc := range cases {
		if got := outputHasRequiredVisionOpenerText(strings.ToLower(tc.text)); got != tc.want {
			t.Fatalf("opener %q: got %v want %v", tc.text, got, tc.want)
		}
	}
}

func TestCoachTurnChecklist_Vision(t *testing.T) {
	got := coachTurnChecklist("USER_MEMORY\n(no saved memory yet)", true)
	mustContain(t, got, "tối đa 4 ý ảnh thật")
	mustContain(t, got, "da hỗn hợp")
	// With MaxCoachValidationRetries == 0 the coach's first output is final, so the
	// checklist tells the model there is no second chance instead of promising retries.
	mustContain(t, got, "no second chance")
}

func TestUserPhotoCoachScenarios_Fixtures(t *testing.T) {
	scenarios := UserPhotoCoachScenarios()
	if len(scenarios) != 2 {
		t.Fatalf("want 2 user photo scenarios, got %d", len(scenarios))
	}
	for _, s := range scenarios {
		t.Run(s.ID, func(t *testing.T) {
			msg := s.CoachUserMessage()
			mustContain(t, msg, "tối đa 4 ý ảnh thật")
			mustContain(t, msg, "da hỗn hợp")
		})
	}
}

func TestNeedsCoachOutputRetry(t *testing.T) {
	vision := `{"visible_observations":["left cheek enlarged pores","2 brown PIH spots on cheek","mild pink cheek tone","rough cheek texture"]}`
	ctx := "## Recent SkinChecks\n- 2026-05-27 oily"
	good := &CoachStructuredOutput{
		Strengths:         []string{"Bạn chụp ảnh rất rõ — đáng khen, bạn đang làm khá tốt rồi đó."},
		SituationAnalysis: "Mày thấy hôm nay left cheek enlarged pores, 2 brown PIH spots on cheek, mild pink cheek tone và rough cheek texture — so với lần trước bạn cũng ghi má hồng.",
		Improvements: []struct {
			Tip string `json:"tip"`
			Why string `json:"why"`
		}{{Tip: "Tối: rửa mặt dịu vùng má trái, thoa kem dưỡng ẩm quanh gò má."}},
		SummaryNotes: "Mai chụp lại cùng góc nhé — cố lên con, mình tin bạn.",
	}
	if needsCoachOutputRetry(vision, ctx, good) {
		t.Fatal("good output should pass coach validation")
	}
	vague := &CoachStructuredOutput{
		Strengths:         []string{"Bạn đang làm tốt lắm."},
		SituationAnalysis: "Da hỗn hợp dễ nổi mụn hôm nay.",
		SummaryNotes:      "Mai chụp lại nhé — mình tin bạn.",
	}
	if !needsCoachOutputRetry(vision, ctx, vague) {
		t.Fatal("generic combo-skin label should need retry")
	}
}

func TestCoachOutputRetryPrompt(t *testing.T) {
	got := coachOutputRetryPrompt(`{"visible_observations":["x"]}`, "## Recent SkinChecks\nfoo", 1)
	// The "/N" total tracks MaxCoachValidationRetries (now 0), so assert only the
	// stable attempt prefix rather than a hard-coded total.
	mustContain(t, got, "attempt 1/")
	mustContain(t, got, "da hỗn hợp")
	mustContain(t, got, "So với lần trước")
}
