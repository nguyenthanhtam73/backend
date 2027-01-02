package ai

import (
	"strings"

	"github.com/dadiary/backend/internal/dto"
)

// onboardingSensitiveSkinSignal decides full sensitive polish vs rednessLight (moderate/marked redness only).
func onboardingSensitiveSkinSignal(out *dto.OnboardingSkinAnalyzeResponse, answers OnboardingCoachUserAnswers) (sensitive, rednessLight bool) {
	if out == nil {
		return false, false
	}
	if strings.EqualFold(strings.TrimSpace(out.SkinTypeGuess), "sensitive") {
		return true, false
	}
	rednessIssue := onboardingFindIssue(out.Issues, "redness")
	drynessIssue := onboardingFindIssue(out.Issues, "dryness")

	if rednessIssue != nil && drynessIssue != nil {
		sensitive = true
	}
	if !sensitive && rednessIssue != nil && drynessIssue != nil {
		sensitive = true
	}
	if !sensitive && rednessIssue != nil && onboardingObservationsSuggestFlaking(out) {
		sensitive = true
	}
	if strings.TrimSpace(strings.ToLower(answers.SkinTypeSelf)) == "sensitive" {
		sensitive = true
	}
	for _, c := range answers.Concerns {
		switch strings.TrimSpace(strings.ToLower(c)) {
		case "sensitive", "weak_barrier":
			sensitive = true
		}
	}

	if sensitive {
		return true, false
	}
	if rednessIssue != nil {
		lvl := normLower(rednessIssue.Level)
		if lvl == "moderate" || lvl == "marked" || lvl == "severe" {
			rednessLight = true
		}
	}
	return false, rednessLight
}

func onboardingFindIssue(issues []dto.OnboardingSkinIssue, id string) *dto.OnboardingSkinIssue {
	for i := range issues {
		if issues[i].ID == id {
			return &issues[i]
		}
	}
	return nil
}

func onboardingObservationsSuggestFlaking(out *dto.OnboardingSkinAnalyzeResponse) bool {
	blob := strings.ToLower(onboardingIssuesBlobJoin(out))
	for _, m := range []string{"bong tróc", "bong tro", "bong nhẹ", "bong nhe", "flaky", "flaking", "flak"} {
		if strings.Contains(blob, m) {
			return true
		}
	}
	return false
}

func onboardingIssuesBlobJoin(out *dto.OnboardingSkinAnalyzeResponse) string {
	var b strings.Builder
	for _, iss := range out.Issues {
		b.WriteString(iss.Why)
		b.WriteByte(' ')
	}
	if out == nil {
		return b.String()
	}
	b.WriteString(out.DetailedObservations)
	b.WriteByte(' ')
	for _, line := range out.VisualObservations {
		b.WriteString(line)
		b.WriteByte(' ')
	}
	if out.SkinObservations != nil {
		b.WriteString(out.SkinObservations.Texture)
		b.WriteString(out.SkinObservations.Cheeks)
	}
	return b.String()
}

func onboardingIssuesHasAcne(issues []dto.OnboardingSkinIssue) bool {
	for _, iss := range issues {
		if iss.ID == "acne" {
			return true
		}
	}
	return false
}
