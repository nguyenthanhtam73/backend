package ai

import (
	"strings"
	"unicode/utf8"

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

var onboardingThamProtectedSubstrings = []string{
	"quầng thâm", "thâm sau mụn", "thâm mụn", "vết thâm mụn",
}

var onboardingThamReplacePhraseOrder = []string{"vết thâm", "đốm thâm"}

// replaceStandaloneOnboardingThamPhrasesOnce swaps one replaceable thâm phrase for label (at most once); idempotent if no eligible phrase remains.
func replaceStandaloneOnboardingThamPhrasesOnce(s, label string) string {
	s = strings.TrimSpace(s)
	if s == "" || label == "" {
		return s
	}
	protected := mergedSubstringRangesInsensitive(s, onboardingThamProtectedSubstrings...)
	for _, phrase := range onboardingThamReplacePhraseOrder {
		if idx, end, ok := firstSubstringOutsideRanges(s, phrase, protected); ok {
			return s[:idx] + label + s[end:]
		}
	}
	for i := 0; i < len(s); {
		if end, ok := atWholeWordFold(s, i, "thâm"); ok {
			if !byteRangeOverlapsAny(i, end, protected) {
				return s[:i] + label + s[end:]
			}
			i = end
			continue
		}
		_, sz := utf8.DecodeRuneInString(s[i:])
		i += sz
	}
	return s
}

func mergedSubstringRangesInsensitive(s string, subs ...string) [][2]int {
	var ranges [][2]int
	for _, sub := range subs {
		ranges = append(ranges, allSubstringRangesInsensitive(s, sub)...)
	}
	return mergeByteRanges(ranges)
}

func allSubstringRangesInsensitive(s, sub string) [][2]int {
	if sub == "" {
		return nil
	}
	low := strings.ToLower(s)
	subLow := strings.ToLower(sub)
	var out [][2]int
	start := 0
	for {
		idx := strings.Index(low[start:], subLow)
		if idx < 0 {
			break
		}
		begin := start + idx
		out = append(out, [2]int{begin, begin + len(subLow)})
		start = begin + len(subLow)
	}
	return out
}

func mergeByteRanges(ranges [][2]int) [][2]int {
	if len(ranges) == 0 {
		return nil
	}
	// sort by start
	for i := 0; i < len(ranges); i++ {
		for j := i + 1; j < len(ranges); j++ {
			if ranges[j][0] < ranges[i][0] {
				ranges[i], ranges[j] = ranges[j], ranges[i]
			}
		}
	}
	out := [][2]int{ranges[0]}
	for _, r := range ranges[1:] {
		last := &out[len(out)-1]
		if r[0] <= last[1] {
			if r[1] > last[1] {
				last[1] = r[1]
			}
			continue
		}
		out = append(out, r)
	}
	return out
}

func byteRangeOverlapsAny(start, end int, protected [][2]int) bool {
	for _, p := range protected {
		if start < p[1] && end > p[0] {
			return true
		}
	}
	return false
}

func firstSubstringOutsideRanges(s, sub string, protected [][2]int) (start, end int, ok bool) {
	for _, r := range allSubstringRangesInsensitive(s, sub) {
		if !byteRangeOverlapsAny(r[0], r[1], protected) {
			return r[0], r[1], true
		}
	}
	return 0, 0, false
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
	return replaceStandaloneOnboardingThamPhrasesOnce(why, label)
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
		return replaceStandaloneOnboardingThamPhrasesOnce(summary, iss.Label)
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

var onboardingPigmentCuePhrases = []string{
	"thâm sau mụn", "vết thâm mụn", "thâm mụn", "tàn nhang", "mảng sạm", "đốm nắng", "đốm nâu", "nám",
}

func onboardingTextMentionsDarkCircles(text string) bool {
	low := strings.ToLower(text)
	return strings.Contains(low, "quầng thâm") || strings.Contains(low, "quầng mắt") ||
		containsWholeWordFold(low, "dark circles") ||
		containsWholeWordFold(low, "under-eye") || containsWholeWordFold(low, "under eye")
}

func onboardingTextMentionsOtherPigmentCue(text string) bool {
	low := strings.ToLower(text)
	for _, p := range onboardingPigmentCuePhrases {
		if strings.Contains(low, p) {
			return true
		}
	}
	return containsWholeWordFold(text, "đốm")
}

func onboardingTextMentionsFaceZone(text string) bool {
	if zoneMentionedInOnboardingWhy(text, onboardingWhyZoneRule{zone: "forehead", viWords: []string{"trán"}, enWords: []string{"forehead"}}, false) {
		return true
	}
	if zoneMentionedInOnboardingWhy(text, onboardingWhyZoneRule{zone: "nose", viWords: []string{"mũi"}, enWords: []string{"nose"}}, false) {
		return true
	}
	if zoneMentionedInOnboardingWhy(text, onboardingWhyZoneRule{zone: "cheeks", viWords: []string{"má"}, viPhrases: []string{"hai má"}, enWords: []string{"cheeks"}}, false) {
		return true
	}
	if zoneMentionedInOnboardingWhy(text, onboardingWhyZoneRule{zone: "chin", viWords: []string{"cằm"}, enWords: []string{"chin"}}, false) {
		return true
	}
	if zoneMentionedInOnboardingWhy(text, onboardingWhyZoneRule{zone: "jaw", viWords: []string{"quai hàm"}, enWords: []string{"jaw", "jawline"}}, false) {
		return true
	}
	if zoneMentionedInOnboardingWhy(text, onboardingWhyZoneRule{zone: "perioral", viWords: []string{"quanh miệng"}, enWords: []string{"around the mouth", "perioral"}}, false) {
		return true
	}
	if zoneMentionedInOnboardingWhy(text, onboardingWhyZoneRule{zone: "temples", viWords: []string{"thái dương"}, enWords: []string{"temples"}}, false) {
		return true
	}
	if zoneMentionedInOnboardingWhy(text, onboardingWhyZoneRule{zone: "t_zone", viWords: []string{"vùng chữ t"}, viPhrases: []string{"trán–mũi–cằm", "trán-mũi-cằm"}, enWords: []string{"t-zone", "t zone"}}, false) {
		return true
	}
	return false
}

func onboardingTextIsDarkCircleOnly(text string) bool {
	if !onboardingTextMentionsDarkCircles(text) {
		return false
	}
	if onboardingTextMentionsFaceZone(text) {
		return false
	}
	if onboardingTextMentionsOtherPigmentCue(text) {
		return false
	}
	return true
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
	{zone: "jaw", viWords: []string{"quai hàm"}, enWords: []string{"jaw", "jawline"}},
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
