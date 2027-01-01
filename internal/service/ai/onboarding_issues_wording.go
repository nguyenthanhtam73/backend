package ai

import (
	"strings"

	"github.com/dadiary/backend/internal/dto"
)

const (
	onboardingDarkSpotsKindPostAcne = "post_acne_marks"
	onboardingDarkSpotsKindSunSpots = "sun_spots"
	onboardingDarkSpotsKindFreckles = "freckles"
	onboardingDarkSpotsKindMelasma  = "melasma_like"
)

var allowedOnboardingDarkSpotsKinds = map[string]struct{}{
	onboardingDarkSpotsKindPostAcne: {},
	onboardingDarkSpotsKindSunSpots: {},
	onboardingDarkSpotsKindFreckles: {},
	onboardingDarkSpotsKindMelasma:  {},
}

func normalizeOnboardingDarkSpotsKind(raw string) string {
	k := normLower(strings.TrimSpace(raw))
	if k == "" {
		return ""
	}
	if _, ok := allowedOnboardingDarkSpotsKinds[k]; ok {
		return k
	}
	return ""
}

func onboardingDarkSpotsDisplayLabel(kind, locale string) string {
	if kind == "" {
		return ""
	}
	if strings.EqualFold(locale, "en") {
		switch kind {
		case onboardingDarkSpotsKindPostAcne:
			return "post-acne marks"
		case onboardingDarkSpotsKindSunSpots:
			return "sun spots"
		case onboardingDarkSpotsKindFreckles:
			return "freckles"
		case onboardingDarkSpotsKindMelasma:
			return "darker patches (possibly melasma)"
		}
		return ""
	}
	switch kind {
	case onboardingDarkSpotsKindPostAcne:
		return "thâm sau mụn"
	case onboardingDarkSpotsKindSunSpots:
		return "đốm nâu do nắng"
	case onboardingDarkSpotsKindFreckles:
		return "tàn nhang"
	case onboardingDarkSpotsKindMelasma:
		return "mảng sạm (có thể là nám)"
	}
	return ""
}

func inferDarkSpotsKindFromMainConcernLabels(rawMain []string) string {
	for _, label := range rawMain {
		if k := inferDarkSpotsKindFromOneMainConcern(label); k != "" {
			return k
		}
	}
	return ""
}

func inferDarkSpotsKindFromOneMainConcern(label string) string {
	for _, clause := range splitAutofillMainConcernClauses(label) {
		if onboardingClauseIsDarkCirclesOnly(tokenizeAutofillMainConcernLabel(clause), clause) {
			continue
		}
		c := strings.ToLower(strings.TrimSpace(clause))
		switch {
		case strings.Contains(clause, "thâm sau mụn"):
			return onboardingDarkSpotsKindPostAcne
		case strings.Contains(clause, "đốm nắng"), strings.Contains(clause, "đốm nâu do nắng"):
			return onboardingDarkSpotsKindSunSpots
		case strings.Contains(clause, "tàn nhang"):
			return onboardingDarkSpotsKindFreckles
		case strings.Contains(clause, "mảng sạm"), strings.Contains(c, "nám") && !strings.Contains(c, "nam giới"):
			return onboardingDarkSpotsKindMelasma
		}
	}
	return ""
}

func alignDarkSpotsWhyWithKind(why, kind, label, locale string) string {
	why = strings.TrimSpace(why)
	if kind == "" || label == "" || why == "" {
		return why
	}
	if kind == onboardingDarkSpotsKindPostAcne {
		return why
	}
	if !strings.EqualFold(locale, "vi") {
		return why
	}
	if !containsWholeWordFold(why, "thâm") {
		return why
	}
	return replaceWholeWordFold(why, "thâm", label)
}

func applyAutofillDarkSpotsKindFromMainConcerns(issues *[]dto.OnboardingSkinIssue, rawMain []string, locale string) {
	if issues == nil {
		return
	}
	kind := inferDarkSpotsKindFromMainConcernLabels(rawMain)
	if kind == "" {
		return
	}
	for i := range *issues {
		if (*issues)[i].ID == "dark_spots" && (*issues)[i].AutoFilled {
			applyDarkSpotsKindToIssue(&(*issues)[i], kind, locale)
		}
	}
}

func applyDarkSpotsKindToIssue(issue *dto.OnboardingSkinIssue, kind, locale string) {
	if issue == nil || issue.ID != "dark_spots" {
		return
	}
	kind = normalizeOnboardingDarkSpotsKind(kind)
	issue.Kind = kind
	issue.Label = onboardingDarkSpotsDisplayLabel(kind, locale)
	if issue.Label != "" {
		issue.Why = alignDarkSpotsWhyWithKind(issue.Why, kind, issue.Label, locale)
	}
}

func scrubOnboardingMiliaTerm(s, locale string) string {
	if !strings.EqualFold(locale, "vi") {
		return s
	}
	if strings.TrimSpace(s) == "" {
		return s
	}
	return replaceWholeWordFold(s, "milia", "hạt kê")
}

func postProcessOnboardingIssues(issues *[]dto.OnboardingSkinIssue, summary *string, locale string) {
	if issues == nil {
		return
	}
	out := dropOnboardingDarkCircleOnlyIssues(*issues)
	for i := range out {
		mergeOnboardingIssueZonesFromWhy(&out[i], locale)
	}
	*issues = out
	if summary != nil {
		*summary = alignOnboardingSummaryDarkSpotsLabels(*summary, out, locale)
	}
}

func alignOnboardingSummaryDarkSpotsLabels(summary string, issues []dto.OnboardingSkinIssue, locale string) string {
	if !strings.EqualFold(locale, "vi") {
		return summary
	}
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return summary
	}
	for _, iss := range issues {
		if iss.ID != "dark_spots" || iss.Kind == "" || iss.Label == "" {
			continue
		}
		if iss.Kind == onboardingDarkSpotsKindPostAcne {
			continue
		}
		if containsWholeWordFold(summary, "thâm") {
			summary = replaceWholeWordFold(summary, "thâm", iss.Label)
		}
	}
	return summary
}

func onboardingIssueIsDarkCircleOnly(iss dto.OnboardingSkinIssue) bool {
	text := strings.TrimSpace(iss.Why + " " + iss.Label)
	if text == "" {
		return false
	}
	return onboardingTextIsDarkCircleOnly(text)
}

func onboardingTextIsDarkCircleOnly(text string) bool {
	tokens := tokenizeAutofillMainConcernLabel(text)
	if onboardingClauseIsDarkCirclesOnly(tokens, text) {
		return true
	}
	low := strings.ToLower(text)
	if containsWholeWordFold(low, "dark circles") || containsWholeWordFold(low, "under-eye") || containsWholeWordFold(low, "under eye") {
		return true
	}
	return false
}

func dropOnboardingDarkCircleOnlyIssues(issues []dto.OnboardingSkinIssue) []dto.OnboardingSkinIssue {
	if len(issues) == 0 {
		return issues
	}
	out := make([]dto.OnboardingSkinIssue, 0, len(issues))
	for _, iss := range issues {
		if onboardingIssueIsDarkCircleOnly(iss) {
			continue
		}
		out = append(out, iss)
	}
	return out
}

type onboardingWhyZoneRule struct {
	zone      string
	viWords   []string
	enWords   []string
	viPhrases []string
}

var onboardingWhyZoneRules = []onboardingWhyZoneRule{
	{zone: "forehead", viWords: []string{"trán"}, enWords: []string{"forehead"}},
	{zone: "nose", viWords: []string{"mũi"}, enWords: []string{"nose"}},
	{zone: "cheeks", viWords: []string{"má"}, viPhrases: []string{"hai má"}, enWords: []string{"cheeks"}},
	{zone: "chin", viWords: []string{"cằm"}, enWords: []string{"chin"}},
	{zone: "jaw", viWords: []string{"quai hàm", "hàm"}, enWords: []string{"jaw", "jawline"}},
	{zone: "perioral", viWords: []string{"quanh miệng"}, enWords: []string{"around the mouth", "perioral"}},
	{zone: "temples", viWords: []string{"thái dương"}, enWords: []string{"temples"}},
	{zone: "t_zone", viWords: []string{"vùng chữ t"}, viPhrases: []string{"trán–mũi–cằm", "trán-mũi-cằm"}, enWords: []string{"t-zone", "t zone"}},
}

func mergeOnboardingIssueZonesFromWhy(issue *dto.OnboardingSkinIssue, locale string) {
	if issue == nil {
		return
	}
	why := strings.TrimSpace(issue.Why)
	if why == "" {
		return
	}
	have := map[string]struct{}{}
	for _, z := range issue.Zones {
		have[z] = struct{}{}
	}
	en := strings.EqualFold(locale, "en")
	for _, rule := range onboardingWhyZoneRules {
		if zoneMentionedInOnboardingWhy(why, rule, en) {
			if _, ok := have[rule.zone]; !ok {
				issue.Zones = append(issue.Zones, rule.zone)
				have[rule.zone] = struct{}{}
			}
		}
	}
	issue.Zones = normalizeOnboardingIssueZones(issue.Zones)
}

func zoneMentionedInOnboardingWhy(why string, rule onboardingWhyZoneRule, en bool) bool {
	for _, p := range rule.viPhrases {
		if containsOnboardingWholePhrase(why, p) {
			return true
		}
	}
	words := rule.viWords
	if en {
		words = rule.enWords
	}
	for _, w := range words {
		if containsOnboardingWholeWord(why, w) {
			return true
		}
	}
	return false
}

func containsOnboardingWholeWord(haystack, word string) bool {
	word = strings.TrimSpace(word)
	if word == "" {
		return false
	}
	// Multi-word zone labels (quanh miệng)
	if strings.Contains(word, " ") {
		return containsOnboardingWholePhrase(haystack, word)
	}
	return containsWholeWordFold(haystack, word)
}

func containsOnboardingWholePhrase(haystack, phrase string) bool {
	h := " " + strings.ToLower(haystack) + " "
	p := " " + strings.ToLower(phrase) + " "
	return strings.Contains(h, p)
}
