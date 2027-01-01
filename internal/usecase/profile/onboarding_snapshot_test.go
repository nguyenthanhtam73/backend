package profile

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func TestSkinAnalysisForOnboardingSnapshot_IssuesEmptyArray(t *testing.T) {
	t.Parallel()
	sa := skinAnalysisForOnboardingSnapshot(&dto.OnboardingSkinAnalyzeResponse{Summary: "ok"})
	if sa.Issues == nil {
		t.Fatal("issues slice must be non-nil")
	}
	b, err := json.Marshal(map[string]any{"skin_analysis": sa})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"issues":[]`) {
		t.Fatalf("%s", b)
	}
}
