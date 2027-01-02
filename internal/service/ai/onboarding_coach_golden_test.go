package ai

import (
	"os"
	"path/filepath"
	"testing"
)

// visionJSONGoldenFixture is fixed for byte-stable coach user-message tests.
var visionJSONGoldenFixture = []byte(`{"summary":"golden-fixture"}`)

func TestBuildOnboardingCoachUserMessage_NoAnswersGoldenBytes(t *testing.T) {
	t.Parallel()
	got := BuildOnboardingCoachUserMessage(visionJSONGoldenFixture, "vi", OnboardingCoachUserAnswers{})
	wantPath := filepath.Join("testdata", "onboarding_coach_user_message_vi_no_answers.txt")
	want, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatalf("read golden %s: %v", wantPath, err)
	}
	if got != string(want) {
		t.Fatalf("coach user message changed without answers (len got=%d want=%d)", len(got), len(want))
	}
}
