package ai

import (
	"strings"
	"unicode"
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
	"quầng thâm", "thâm quầng", "thâm sau mụn", "thâm mụn", "vết thâm mụn",
}

var onboardingThamReplacePhraseOrder = []string{"mảng thâm", "vết thâm", "đốm thâm"}

var onboardingDropNheAfterLabelNextWords = []string{"và", "hoặc", "hay"}

var onboardingDropNheZonePrefixes = []string{"ở", "trên", "vùng", "quanh", "dưới"}

var onboardingThamNegationPhrases = []string{"không có", "không thấy", "không còn"}

// replaceStandaloneOnboardingThamPhrases swaps every replaceable thâm phrase for label; idempotent when label is in the protected set.
func replaceStandaloneOnboardingThamPhrases(s, label string) string {
	s = strings.TrimSpace(s)
	if s == "" || label == "" {
		return s
	}
	for {
		next := replaceOneStandaloneOnboardingThamPhrase(s, label)
		if next == s {
			return polishOnboardingDarkSpotsLabelWording(s, label)
		}
		s = next
	}
}

func polishOnboardingDarkSpotsLabelWording(s, label string) string {
	s = dropNheAfterOnboardingLabel(s, label)
	return collapseDuplicateOnboardingLabels(s, label)
}

func onboardingRuneIsLabelBoundary(r rune) bool {
	return r == utf8.RuneError || unicode.IsSpace(r) || unicode.IsPunct(r)
}

func onboardingLabelHasBoundaryBefore(s string, start int) bool {
	if start <= 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(s[:start])
	return onboardingRuneIsLabelBoundary(r)
}

func onboardingLabelHasBoundaryAfter(s string, end int) bool {
	if end >= len(s) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(s[end:])
	return onboardingRuneIsLabelBoundary(r)
}

func boundedLabelAt(s, label string, from int) (start, end int, ok bool) {
	if from < 0 || from > len(s) {
		return 0, 0, false
	}
	tail := s[from:]
	for _, r := range allSubstringRangesInsensitive(tail, label) {
		start = from + r[0]
		end = from + r[1]
		if onboardingLabelHasBoundaryBefore(s, start) && onboardingLabelHasBoundaryAfter(s, end) {
			return start, end, true
		}
	}
	return 0, 0, false
}

func skipUnicodeSpaces(s string, i int) int {
	for i < len(s) {
		r, sz := utf8.DecodeRuneInString(s[i:])
		if !unicode.IsSpace(r) {
			break
		}
		i += sz
	}
	return i
}

func matchOnboardingDuplicateLabelSep(s string, i int, sepCore string) (end int, ok bool) {
	i = skipUnicodeSpaces(s, i)
	if sepCore == "," {
		if i >= len(s) || s[i] != ',' {
			return 0, false
		}
		return skipUnicodeSpaces(s, i+1), true
	}
	wordEnd, ok := atWholeWordFold(s, i, sepCore)
	if !ok {
		return 0, false
	}
	return skipUnicodeSpaces(s, wordEnd), true
}

func collapseDuplicateOnboardingLabels(s, label string) string {
	label = strings.TrimSpace(label)
	if s == "" || label == "" {
		return s
	}
	seps := []string{"và", ",", "hoặc", "hay"}
	for {
		r1Start, r1End, r2End, ok := findDuplicateOnboardingLabelCollapse(s, label, seps)
		if !ok {
			return s
		}
		s = s[:r1Start] + s[r1Start:r1End] + s[r2End:]
	}
}

func findDuplicateOnboardingLabelCollapse(s, label string, seps []string) (r1Start, r1End, r2End int, ok bool) {
	for from := 0; from < len(s); {
		r1Start, r1End, found := boundedLabelAt(s, label, from)
		if !found {
			from++
			continue
		}
		for _, sep := range seps {
			mid, ok := matchOnboardingDuplicateLabelSep(s, r1End, sep)
			if !ok {
				continue
			}
			r2Start, r2End, ok := boundedLabelAt(s, label, mid)
			if ok && r2Start == mid {
				return r1Start, r1End, r2End, true
			}
		}
		from = r1End
	}
	return 0, 0, 0, false
}

func dropNheAfterOnboardingLabel(s, label string) string {
	label = strings.TrimSpace(label)
	if s == "" || label == "" {
		return s
	}
	var b strings.Builder
	from := 0
	for {
		_, end, ok := boundedLabelAt(s, label, from)
		if !ok {
			b.WriteString(s[from:])
			break
		}
		b.WriteString(s[from:end])
		j := end
		if jTrim := skipUnicodeSpaces(s, end); jTrim < len(s) {
			if nheEnd, ok := atWholeWordFold(s, jTrim, "nhẹ"); ok && onboardingLabelHasBoundaryAfter(s, nheEnd) &&
				onboardingMayDropNheAfterLabel(s, nheEnd) {
				j = skipUnicodeSpaces(s, nheEnd)
				if j < len(s) {
					r, _ := utf8.DecodeRuneInString(s[j:])
					if unicode.IsLetter(r) && b.Len() > 0 {
						last, _ := utf8.DecodeLastRuneInString(b.String())
						if last != 0 && !unicode.IsSpace(last) {
							b.WriteByte(' ')
						}
					}
				}
			}
		}
		from = j
	}
	return b.String()
}

func replaceOneStandaloneOnboardingThamPhrase(s, label string) string {
	protected := thamReplacementProtectedSubstrings(s, label)
	for _, phrase := range onboardingThamReplacePhraseOrder {
		for {
			idx, end, ok := firstSubstringOutsideRanges(s, phrase, protected)
			if !ok {
				break
			}
			if onboardingThamPhraseBlockedByNegation(s, idx) {
				protected = append(protected, [2]int{idx, end})
				continue
			}
			return insertOnboardingLabelReplacement(s, idx, end, label)
		}
	}
	firstWord := onboardingLabelFirstWord(label)
	for i := 0; i < len(s); {
		thamEnd, ok := atWholeWordFold(s, i, "thâm")
		if !ok {
			_, sz := utf8.DecodeRuneInString(s[i:])
			i += sz
			continue
		}
		replaceStart, replaceEnd := i, thamEnd
		if firstWord != "" {
			if pwStart, pwEnd, ok := precedingWordEndBefore(s, i); ok {
				if wEnd, ok := atWholeWordFold(s, pwStart, firstWord); ok && wEnd == pwEnd {
					replaceStart = pwStart
				}
			}
		}
		if !byteRangeOverlapsAny(replaceStart, replaceEnd, protected) &&
			!onboardingThamPhraseBlockedByNegation(s, replaceStart) {
			return insertOnboardingLabelReplacement(s, replaceStart, replaceEnd, label)
		}
		i = thamEnd
	}
	return s
}

func onboardingLabelFirstWord(label string) string {
	fields := strings.Fields(strings.TrimSpace(label))
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func precedingWordEndBefore(s string, i int) (wordStart, wordEnd int, ok bool) {
	if i <= 0 {
		return 0, 0, false
	}
	j := i
	for j > 0 {
		r, sz := utf8.DecodeLastRuneInString(s[:j])
		if !unicode.IsSpace(r) {
			break
		}
		j -= sz
	}
	if j <= 0 {
		return 0, 0, false
	}
	wordEnd = j
	start := wordEnd
	for start > 0 {
		r, sz := utf8.DecodeLastRuneInString(s[:start])
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			start -= sz
			continue
		}
		break
	}
	if start == wordEnd {
		return 0, 0, false
	}
	return start, wordEnd, true
}

func onboardingClauseStartBefore(s string, idx int) int {
	if idx <= 0 {
		return 0
	}
	i := idx
	for i > 0 {
		_, sz := utf8.DecodeLastRuneInString(s[:i])
		if sz == 0 {
			break
		}
		pos := i - sz
		r, _ := utf8.DecodeRuneInString(s[pos:])
		if r == ',' || r == ';' || r == ':' || r == '.' || r == '!' || r == '?' {
			return pos + utf8.RuneLen(r)
		}
		i = pos
	}
	return 0
}

func onboardingThamPhraseBlockedByNegation(s string, phraseStart int) bool {
	clauseStart := onboardingClauseStartBefore(s, phraseStart)
	before := strings.TrimSpace(s[clauseStart:phraseStart])
	if before == "" {
		return false
	}
	toks := tokenizeForSummaryMatch(before)
	if len(toks) == 0 {
		return false
	}
	win := len(toks) - 3
	if win < 0 {
		win = 0
	}
	for i := win; i < len(toks); i++ {
		for _, p := range onboardingThamNegationPhrases {
			if _, ok := phraseTokenMatchAt(toks, i, p); ok {
				return true
			}
		}
		switch toks[i] {
		case "không", "chưa", "chẳng", "chả", "đâu", "hề":
			return true
		}
		if viNegationWordBeforeCon(toks[i]) {
			return true
		}
	}
	return false
}

func onboardingMayDropNheAfterLabel(s string, nheEnd int) bool {
	j := skipUnicodeSpaces(s, nheEnd)
	if j >= len(s) {
		return true
	}
	r, _ := utf8.DecodeRuneInString(s[j:])
	if unicode.IsPunct(r) {
		return true
	}
	for _, w := range onboardingDropNheAfterLabelNextWords {
		if _, ok := atWholeWordFold(s, j, w); ok {
			return true
		}
	}
	for _, z := range onboardingDropNheZonePrefixes {
		if _, ok := atWholeWordFold(s, j, z); ok {
			return true
		}
	}
	return false
}

func thamReplacementProtectedSubstrings(s, label string) [][2]int {
	subs := append([]string(nil), onboardingThamProtectedSubstrings...)
	if strings.TrimSpace(label) != "" {
		subs = append(subs, label)
	}
	return mergedSubstringRangesInsensitive(s, subs...)
}

func onboardingSentenceStartBefore(s string, idx int) bool {
	j := idx
	for j > 0 && (s[j-1] == ' ' || s[j-1] == '\t' || s[j-1] == '\n') {
		j--
	}
	if j == 0 {
		return true
	}
	switch s[j-1] {
	case '.', '!', '?', ':':
		return true
	default:
		return false
	}
}

func insertOnboardingLabelReplacement(s string, start, end int, label string) string {
	insert := label
	if onboardingSentenceStartBefore(s, start) {
		insert = capitalizeFirstRune(label)
	}
	return s[:start] + insert + s[end:]
}

func capitalizeFirstRune(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	r, sz := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}
	return string(unicode.ToUpper(r)) + s[sz:]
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
	return replaceStandaloneOnboardingThamPhrases(why, label)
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
	out := make([]dto.OnboardingSkinIssue, len(*issues))
	copy(out, *issues)
	for i := range out {
		mergeOnboardingIssueZonesFromWhy(&out[i], locale)
		if out[i].ID == "dark_spots" && out[i].Kind != "" && out[i].Label != "" &&
			out[i].Kind != onboardingDarkSpotsKindPostAcne && strings.EqualFold(locale, "vi") {
			out[i].Why = alignDarkSpotsWhyWithKind(out[i].Why, out[i].Kind, out[i].Label, locale)
		}
	}
	out = dropOnboardingDarkCircleOnlyIssues(out)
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
		return replaceStandaloneOnboardingThamPhrases(summary, iss.Label)
	}
	return summary
}

var onboardingFaceZoneIDs = map[string]struct{}{
	"forehead": {}, "nose": {}, "cheeks": {}, "chin": {},
	"jaw": {}, "perioral": {}, "temples": {}, "t_zone": {},
}

func onboardingIssueZonesIncludeFaceZone(zones []string) bool {
	for _, z := range zones {
		if _, ok := onboardingFaceZoneIDs[z]; ok {
			return true
		}
	}
	return false
}

func onboardingTextMentionsDarkCircles(text string) bool {
	low := strings.ToLower(text)
	return strings.Contains(low, "quầng thâm") || strings.Contains(low, "quầng mắt") ||
		strings.Contains(low, "thâm quầng") ||
		containsWholeWordFold(low, "dark circles") ||
		containsWholeWordFold(low, "under-eye") || containsWholeWordFold(low, "under eye")
}

func shouldDropOnboardingDarkCircleDarkSpotTile(iss dto.OnboardingSkinIssue) bool {
	if iss.ID != "dark_spots" {
		return false
	}
	if onboardingIssueZonesIncludeFaceZone(iss.Zones) {
		return false
	}
	return onboardingTextMentionsDarkCircles(strings.TrimSpace(iss.Why + " " + iss.Label))
}

func dropOnboardingDarkCircleOnlyIssues(issues []dto.OnboardingSkinIssue) []dto.OnboardingSkinIssue {
	if len(issues) == 0 {
		return issues
	}
	out := make([]dto.OnboardingSkinIssue, 0, len(issues))
	for _, iss := range issues {
		if shouldDropOnboardingDarkCircleDarkSpotTile(iss) {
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
