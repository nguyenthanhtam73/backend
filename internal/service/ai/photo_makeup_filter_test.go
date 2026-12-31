package ai

import (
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
		PhotoQuality: "good",
		PhotoAssessment: struct {
			MakeupFilter string `json:"makeup_filter"`
		}{MakeupFilter: "clear"},
		SkinObservations:     dto.OnboardingSkinObservations{OverallSkinType: "normal"},
		DetailedObservations: "Da trông đều trên ảnh.",
	}
	out := mapOnboardingVisionRaw(raw, "vi")
	if out.PhotoQuality.Sufficient {
		t.Fatal("makeup_filter clear must mark photo insufficient")
	}
	if out.PhotoQuality.LimitedReason != PhotoLimitedReasonMakeupFilter {
		t.Fatalf("limited reason: %q", out.PhotoQuality.LimitedReason)
	}
	alignOnboardingMorphology(&out, "vi")
	if len(out.ClarifyQuestions) != 1 || !strings.Contains(out.ClarifyQuestions[0], "filter") {
		t.Fatalf("onboarding clarify: %v", out.ClarifyQuestions)
	}
}

func TestPhotoNoteTag_MakeupFilter(t *testing.T) {
	t.Parallel()
	if tag := PhotoNoteTagFromVision(`{"photo_assessment":{"makeup_filter":"clear","limitations":""}}`); tag != photoNoteTagMakeupFilter {
		t.Fatalf("from field: %q", tag)
	}
	if tag := PhotoNoteTag("ảnh có filter làm mịn da", ""); tag != photoNoteTagMakeupFilter {
		t.Fatalf("from text: %q", tag)
	}
}
