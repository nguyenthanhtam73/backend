package ai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func TestVisionObservationSchemaBlock_MakeupFilterRule(t *testing.T) {
	t.Parallel()
	block := VisionObservationSchemaBlock
	for _, needle := range []string{
		`"makeup_filter"`, "light_or_unsure", "plastic-smooth", "dark or deep skin", "tông sẫm",
	} {
		if !strings.Contains(block, needle) {
			t.Fatalf("VisionObservationSchemaBlock missing %q", needle)
		}
	}
	if !strings.Contains(OnboardingSkinJSONSchemaBlock, "makeup_filter") {
		t.Fatal("onboarding schema missing makeup_filter")
	}
}

func TestClassifyCheckInPhotoEvidence_MakeupFilter(t *testing.T) {
	t.Parallel()
	okRaw := `{"photo_assessment":{"limitations":""},"visible_observations":["má: ổn"],"uncertainty_note":""}`
	for _, filter := range []string{"", "none", "light_or_unsure"} {
		raw := okRaw
		if filter != "" {
			raw = `{"photo_assessment":{"limitations":"","makeup_filter":"` + filter + `"},"visible_observations":["má: ổn"]}`
		}
		ev := ClassifyCheckInPhotoEvidence("ok", raw)
		if ev.Kind != PhotoEvidenceOK || ev.Limited || ev.Reason != "" {
			t.Fatalf("filter %q: %+v", filter, ev)
		}
	}
	clear := ClassifyCheckInPhotoEvidence("ok", `{"photo_assessment":{"makeup_filter":"clear","limitations":""},"visible_observations":[]}`)
	if clear.Kind != PhotoEvidenceLimited || !clear.Limited || clear.Reason != PhotoLimitedReasonMakeupFilter {
		t.Fatalf("clear: %+v", clear)
	}
	blurStill := ClassifyCheckInPhotoEvidence("ok", `{"photo_assessment":{"makeup_filter":"clear","limitations":"ảnh hơi mờ"},"visible_observations":[]}`)
	if blurStill.Reason != PhotoLimitedReasonMakeupFilter {
		t.Fatalf("clear wins over blur note: %+v", blurStill)
	}
}

func TestClarifyRetakeLine_MakeupFilterVsDefault(t *testing.T) {
	t.Parallel()
	viMakeup := ClarifyRetakeLine(PhotoLimitedReasonMakeupFilter, "vi")
	if !strings.Contains(viMakeup, "filter") || strings.Contains(strings.ToLower(viMakeup), "mày") {
		t.Fatalf("vi makeup retake: %q", viMakeup)
	}
	enMakeup := ClarifyRetakeLine(PhotoLimitedReasonMakeupFilter, "en")
	if !strings.Contains(enMakeup, "Wash off makeup") {
		t.Fatalf("en makeup retake: %q", enMakeup)
	}
	viBlur := ClarifyRetakeLine("", "vi")
	if !strings.Contains(viBlur, "chính diện") || strings.Contains(viBlur, "trang điểm") {
		t.Fatalf("default vi retake: %q", viBlur)
	}
}

func TestCheckInConfidence_LimitedMakeupFilterRetake(t *testing.T) {
	t.Parallel()
	_, _, qs := CheckInConfidence(CheckInPhotoEvidence{
		Kind:    PhotoEvidenceLimited,
		Limited: true,
		Reason:  PhotoLimitedReasonMakeupFilter,
	}, "", nil, "vi")
	if len(qs) != 1 || !strings.Contains(qs[0], "filter") {
		t.Fatalf("makeup clarify: %v", qs)
	}
	_, _, en := CheckInConfidence(CheckInPhotoEvidence{Kind: PhotoEvidenceLimited, Reason: PhotoLimitedReasonMakeupFilter}, "", nil, "en")
	if len(en) != 1 || !strings.Contains(en[0], "filter") {
		t.Fatalf("en makeup clarify: %v", en)
	}
	_, _, dark := CheckInConfidence(CheckInPhotoEvidence{Kind: PhotoEvidenceLimited}, "", nil, "vi")
	if len(dark) != 1 || strings.Contains(dark[0], "trang điểm") {
		t.Fatalf("default limited clarify: %v", dark)
	}
}

func TestMapOnboardingVision_MakeupFilterClear(t *testing.T) {
	t.Parallel()
	raw := onboardingVisionRaw{
		PhotoQuality:         "good",
		PhotoAssessment:      json.RawMessage(`{"makeup_filter":"clear"}`),
		SkinObservations:     dto.OnboardingSkinObservations{OverallSkinType: "normal"},
		DetailedObservations: "Da trông đều trên ảnh.",
	}
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	if out.PhotoQuality.Sufficient {
		t.Fatal("makeup_filter clear must mark photo insufficient")
	}
	if out.PhotoQuality.LimitedReason != PhotoLimitedReasonMakeupFilter {
		t.Fatalf("limited reason: %q", out.PhotoQuality.LimitedReason)
	}
	wantTip := ClarifyRetakeLine(PhotoLimitedReasonMakeupFilter, "vi")
	if len(out.PhotoQuality.Tips) != 1 || out.PhotoQuality.Tips[0] != wantTip {
		t.Fatalf("photo_quality.tips: %v want %q", out.PhotoQuality.Tips, wantTip)
	}
	if strings.Contains(strings.Join(out.PhotoQuality.Tips, " "), "mày") {
		t.Fatalf("tips must not use «mày»: %v", out.PhotoQuality.Tips)
	}
	alignOnboardingMorphology(&out, "vi")
	if len(out.ClarifyQuestions) != 1 || !strings.Contains(out.ClarifyQuestions[0], "filter") {
		t.Fatalf("onboarding clarify: %v", out.ClarifyQuestions)
	}
}

func TestBuildOnboardingCoachUserMessage_CarriesLimitedReason(t *testing.T) {
	t.Parallel()
	vision := dto.OnboardingSkinAnalyzeResponse{
		DetailedObservations: "Da trông đều.",
		SkinTypeGuess:        "normal",
	}
	vision.PhotoQuality.Sufficient = false
	vision.PhotoQuality.LimitedReason = PhotoLimitedReasonMakeupFilter
	vision.PhotoQuality.Tips = ClarifyRetakeTips(PhotoLimitedReasonMakeupFilter, "vi")
	raw, err := json.Marshal(vision)
	if err != nil {
		t.Fatal(err)
	}
	msg := BuildOnboardingCoachUserMessage(raw, "vi", OnboardingCoachUserAnswers{})
	if !strings.Contains(msg, "limited_reason") || !strings.Contains(msg, "makeup_filter") {
		t.Fatalf("coach input must include limited_reason in JSON and rules: snippet %q", msg[len(msg)/2:])
	}
	if !strings.Contains(msg, "filter") {
		t.Fatal("coach rule must mention makeup/filter handling")
	}
	if !strings.Contains(OnboardingCoachSystemPrompt(), "makeup_filter") {
		t.Fatal("system prompt must describe makeup_filter poor-photo path")
	}
	enMsg := BuildOnboardingCoachUserMessage(raw, "en", OnboardingCoachUserAnswers{})
	if !strings.Contains(enMsg, "wash off makeup") || !strings.Contains(enMsg, `"limited_reason":"makeup_filter"`) {
		t.Fatal("en coach message must embed limited_reason and makeup retake rule")
	}
}

func TestPhotoNoteTag_MakeupFilterOnlyWhenClearField(t *testing.T) {
	t.Parallel()
	if tag := PhotoNoteTagFromVision(`{"photo_assessment":{"makeup_filter":"clear","limitations":""}}`); tag != photoNoteTagMakeupFilter {
		t.Fatalf("from field: %q", tag)
	}
	if tag := PhotoNoteTag("ảnh có filter làm mịn da", ""); tag != photoNoteTagOther {
		t.Fatalf("mention alone must not be makeup_filter tag: %q", tag)
	}
}

func TestMakeupMentionInNotesDoesNotLimitWhenNotClear(t *testing.T) {
	t.Parallel()
	filters := []string{"none", "light_or_unsure"}
	for _, mf := range filters {
		raw := `{"photo_assessment":{"makeup_filter":"` + mf + `","limitations":"có trang điểm nhẹ, filter nhẹ"},"visible_observations":["má: ổn"],"uncertainty_note":"không filter"}`
		ev := ClassifyCheckInPhotoEvidence("ok", raw)
		if ev.Kind != PhotoEvidenceOK {
			t.Fatalf("filter %s: evidence %+v", mf, ev)
		}
		if tag := PhotoNoteTagFromVision(raw); tag == photoNoteTagMakeupFilter {
			t.Fatalf("filter %s: tag must not be makeup_filter", mf)
		}
	}
	missing := `{"photo_assessment":{"limitations":"có trang điểm nhẹ"},"visible_observations":["má: ổn"],"uncertainty_note":"không filter"}`
	if ev := ClassifyCheckInPhotoEvidence("ok", missing); ev.Kind != PhotoEvidenceOK {
		t.Fatalf("missing field: %+v", ev)
	}
}

func TestMakeupFilterJSONValueTypes(t *testing.T) {
	t.Parallel()
	blurNeedle := "ảnh hơi mờ, thiếu sáng"
	for _, bad := range []string{`true`, `1`, `null`, `{"on":true}`} {
		raw := `{"photo_assessment":{"makeup_filter":` + bad + `,"limitations":"` + blurNeedle + `"},"visible_observations":[]}`
		ev := ClassifyCheckInPhotoEvidence("ok", raw)
		if ev.Kind != PhotoEvidenceLimited || ev.Reason == PhotoLimitedReasonMakeupFilter {
			t.Fatalf("bad makeup_filter %s: %+v", bad, ev)
		}
		lim, _, ok := visionPhotoNotes(raw)
		if !ok || !strings.Contains(lim, "mờ") {
			t.Fatalf("bad makeup_filter %s: vision notes not parsed", bad)
		}
	}
	raw := onboardingVisionRaw{
		PhotoQuality:         "good",
		PhotoAssessment:      json.RawMessage(`{"makeup_filter":true}`),
		SkinObservations:     dto.OnboardingSkinObservations{OverallSkinType: "normal"},
		DetailedObservations: "Da ổn.",
	}
	out := mapOnboardingVisionRaw(raw, "vi", OnboardingCoachUserAnswers{})
	if !out.PhotoQuality.Sufficient {
		t.Fatal("non-string makeup_filter must not mark insufficient")
	}
}

func TestPhotoEvidencePromptBlock_RetakeLines(t *testing.T) {
	t.Parallel()
	blur := PhotoEvidencePromptBlock(CheckInPhotoEvidence{Kind: PhotoEvidenceLimited, Note: "mờ", Limited: true}, "vi")
	if !strings.Contains(blur, "Giữ tay chắc") {
		t.Fatalf("blur limited should include full retake tips: %q", blur)
	}
	makeup := PhotoEvidencePromptBlock(CheckInPhotoEvidence{
		Kind: PhotoEvidenceLimited, Limited: true, Reason: PhotoLimitedReasonMakeupFilter,
	}, "vi")
	if strings.Contains(makeup, "Giữ tay chắc") {
		t.Fatalf("makeup limited should be single line: %q", makeup)
	}
	if !strings.Contains(makeup, "filter") {
		t.Fatal("makeup retake missing filter wording")
	}
}
