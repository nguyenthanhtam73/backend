package ai

import (
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func TestCheckInConfidence_PhotoEvidence(t *testing.T) {
	t.Parallel()
	level, needs, qs := CheckInConfidence(CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, `{"zone_observations":[]}`, nil, "vi")
	if level != ConfidenceHigh || needs || len(qs) != 0 {
		t.Fatalf("ok: %s needs=%v qs=%v", level, needs, qs)
	}
	level, needs, qs = CheckInConfidence(CheckInPhotoEvidence{Kind: PhotoEvidenceLimited}, "", nil, "vi")
	if level != ConfidenceLow || !needs || len(qs) != 1 {
		t.Fatalf("limited: %s needs=%v qs=%v", level, needs, qs)
	}
	if !strings.Contains(qs[0], "chính diện") {
		t.Fatalf("limited photo should ask one front retake: %v", qs)
	}
	assertPoorPhotoClarifyNoBumpAsk(t, qs)
	level, needs, qs = CheckInConfidence(CheckInPhotoEvidence{Kind: PhotoEvidenceSkip}, `{"zone_observations":[{"zone":"chin","cue":"nốt nhỏ màu da nổi cao tròn mịn","severity":"mild"}]}`, nil, "vi")
	if level != ConfidenceLow || needs || len(qs) != 0 {
		t.Fatalf("skip: %s needs=%v qs=%v", level, needs, qs)
	}
}

func TestCheckInConfidence_LookAlikeAsksUntilAnswered(t *testing.T) {
	t.Parallel()
	vision := `{"zone_observations":[{"zone":"left_cheek","cue":"nốt nhỏ màu da nổi cao tròn mịn","severity":"mild"}]}`
	level, needs, qs := CheckInConfidence(CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, vision, nil, "vi")
	if level == ConfidenceHigh {
		t.Fatalf("look-alike should not stay high, got %s", level)
	}
	if !needs || len(qs) == 0 {
		t.Fatal("look-alike should ask")
	}
	joined := strings.Join(qs, " ")
	if !strings.Contains(joined, "cứng như hạt cát") {
		t.Fatalf("missing firmness question: %v", qs)
	}
	if strings.Count(joined, "?") > 1 {
		t.Fatalf("more than 1 follow-up question: %v", qs)
	}

	answered := photoContextJSON(t, nil, &dto.SkinContextInput{Firmness: "firm", Duration: "months", Pain: "none"})
	level, needs, qs = CheckInConfidence(CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, vision, answered, "vi")
	if needs || len(qs) != 0 {
		t.Fatalf("answered skin_context should clear questions, got %v", qs)
	}
	if level == ConfidenceLow {
		t.Fatalf("answered look-alike stayed low")
	}
}

func TestConfidenceAfterAnswers_RaisesLowWhenNothingLeftToAsk(t *testing.T) {
	t.Parallel()
	if got := confidenceAfterAnswers(ConfidenceLow, true, nil); got != ConfidenceMedium {
		t.Fatalf("raised %s", got)
	}
	if got := confidenceAfterAnswers(ConfidenceLow, true, []string{"Chụp lại gần cửa sổ."}); got != ConfidenceLow {
		t.Fatalf("retake tip should keep low, got %s", got)
	}
	if got := confidenceAfterAnswers(ConfidenceLow, false, nil); got != ConfidenceLow {
		t.Fatalf("unasked low read changed to %s", got)
	}
	if got := confidenceAfterAnswers(ConfidenceHigh, true, nil); got != ConfidenceHigh {
		t.Fatalf("high changed to %s", got)
	}

	// Redness is already denied, so this low read does not ask. Answering
	// touch must not promote it.
	vision := `{"zone_observations":[{"zone":"left_cheek","cue":"nốt nhỏ màu da nổi cao, không thấy đỏ sưng","severity":"mild"}]}`
	answered := photoContextJSON(t, nil, &dto.SkinContextInput{Firmness: "firm", Duration: "months", Pain: "none"})
	level, needs, qs := CheckInConfidence(CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, vision, answered, "vi")
	if level != ConfidenceLow || needs || len(qs) != 0 {
		t.Fatalf("denied-redness read %s needs=%v qs=%v", level, needs, qs)
	}
}

func TestCheckInConfidence_LimitedPhotoFrontRetakeClarify(t *testing.T) {
	t.Parallel()
	closeup := photoContextJSON(t, []dto.PhotoMetaImage{{Index: 0, Kind: dto.PhotoKindCloseup, Zone: "left_cheek"}}, nil)
	_, _, qs := CheckInConfidence(CheckInPhotoEvidence{Kind: PhotoEvidenceLimited}, "", closeup, "vi")
	assertPoorPhotoClarifyNoBumpAsk(t, qs)
	if !strings.Contains(qs[0], "Chụp lại") {
		t.Fatalf("limited photo clarify: %v", qs)
	}
	_, _, en := CheckInConfidence(CheckInPhotoEvidence{Kind: PhotoEvidenceLimited}, "", closeup, "en")
	assertPoorPhotoClarifyNoBumpAsk(t, en)
	if !strings.Contains(strings.ToLower(en[0]), "retake") {
		t.Fatalf("english limited clarify: %v", en)
	}
}

func assertPoorPhotoClarifyNoBumpAsk(t *testing.T, qs []string) {
	t.Helper()
	if len(qs) != 1 {
		t.Fatalf("want one clarify question, got %v", qs)
	}
	joined := strings.ToLower(qs[0])
	forbidden := []string{
		"chụp thêm", "thêm 1 ảnh", "chiếu ngang", "nghiêng", "another photo", "side light", "side-light",
	}
	for _, f := range forbidden {
		if strings.Contains(joined, f) {
			t.Fatalf("forbidden %q in %q", f, qs[0])
		}
	}
	if strings.Contains(joined, "nốt") || strings.Contains(joined, "bump") {
		t.Fatalf("poor photo clarify must not ask about bumps: %q", qs[0])
	}
}
