package ai

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dadiary/backend/internal/dto"
	"golang.org/x/text/unicode/norm"
)

const cheekAreaVI = "vùng má"
const cheekAreaEN = "cheek area"

// FilterCoachOutputForCheekSide strips or rewrites cheek left/right wording when
// sides are unknown; rewrites photo-edge phrases in cues when sides are known.
func FilterCoachOutputForCheekSide(out *CoachStructuredOutput, photoCtx json.RawMessage, locale string) {
	if out == nil {
		return
	}
	doc := dto.DecodePhotoContext(photoCtx)
	known := CheekSideKnown(doc)
	en := strings.EqualFold(strings.TrimSpace(locale), "en")

	out.SituationAnalysis = polishCheekUserCopy(out.SituationAnalysis, photoCtx, known, en)
	out.ConcernAlignment = polishCheekUserCopy(out.ConcernAlignment, photoCtx, known, en)

	if len(out.ZoneNotesRaw) > 0 {
		var items []map[string]any
		if json.Unmarshal(out.ZoneNotesRaw, &items) == nil {
			if known {
				for i := range items {
					note, _ := items[i]["note"].(string)
					items[i]["note"] = polishCheekUserCopy(note, photoCtx, true, en)
				}
			} else {
				polishUnknownCheekZoneNotes(items, en)
			}
			if b, err := json.Marshal(items); err == nil {
				out.ZoneNotesRaw = b
			}
		}
	}
	if len(out.SkinScoreNotesRaw) > 0 {
		var obj map[string]string
		if json.Unmarshal(out.SkinScoreNotesRaw, &obj) == nil {
			for k, v := range obj {
				obj[k] = polishCheekUserCopy(v, photoCtx, known, en)
			}
			if b, err := json.Marshal(obj); err == nil {
				out.SkinScoreNotesRaw = b
			}
		}
	}
}

func polishCheekUserCopy(s string, photoCtx json.RawMessage, known, en bool) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	if !known {
		return softenUnknownCheekSides(s, en)
	}
	before := s
	out := rewritePhotoEdgeCheekCue(s, photoCtx, en)
	return capitalizeCheekPolishSentences(before, out)
}

// userFacingZoneNote builds fallback / cue text from a vision cue and stored user zone.
func userFacingZoneNote(cue, userZone string, photoCtx json.RawMessage, locale string) string {
	_ = userZone
	cue = strings.TrimSpace(cue)
	if cue == "" {
		return ""
	}
	en := strings.EqualFold(strings.TrimSpace(locale), "en")
	if !en {
		cue = ToVietnameseSkinWords(cue)
		if leftoverEnglish(cue) {
			return ""
		}
	}
	body := polishCheekUserCopy(cue, photoCtx, CheekSideKnown(dto.DecodePhotoContext(photoCtx)), en)
	if body == "" {
		return ""
	}
	if !en {
		return normalizeZoneLooksLike(body)
	}
	if !noteSaysLooksLike(body) {
		return ensureSentencePeriod("Looks like " + body)
	}
	return ensureSentencePeriod(body)
}

func rewritePhotoEdgeCheekCue(s string, photoCtx json.RawMessage, _ bool) string {
	out := norm.NFC.String(strings.TrimSpace(s))
	if out == "" {
		return out
	}
	swap := ShouldSwapCheeks(dto.DecodePhotoContext(photoCtx))
	out = rewritePhotoEdgeCheekCueVI(out, swap)
	out = rewritePhotoEdgeCheekCueEN(out, swap)
	return strings.TrimSpace(out)
}

// capitalizeCheekPolishSentences uppercases the first letter of each sentence whose
// content changed during cheek-side polish. Unaffected sentences and mixed-case tokens
// (pH, iPhone, …) are left as-is.
func capitalizeCheekPolishSentences(before, after string) string {
	if before == after {
		return after
	}
	out := after
	beforeSents := polishSentenceRanges(before)
	afterSents := polishSentenceRanges(out)
	for i := range afterSents {
		a0, a1 := afterSents[i][0], afterSents[i][1]
		afterSent := strings.TrimSpace(out[a0:a1])
		beforeSent := ""
		if i < len(beforeSents) {
			beforeSent = strings.TrimSpace(before[beforeSents[i][0]:beforeSents[i][1]])
		}
		if afterSent != beforeSent {
			out = capitalizePolishedSentenceStart(out, a0, a1)
		}
	}
	return out
}

func capitalizePolishedSentenceStart(s string, start, end int) string {
	if start < 0 || end > len(s) || start >= end {
		return s
	}
	for i := start; i < end; {
		r, size := utf8.DecodeRuneInString(s[i:])
		if !unicode.IsLetter(r) {
			if !unicode.IsSpace(r) && !isOpeningQuoteOrBracket(r) {
				return s
			}
			i += size
			continue
		}
		if wordHasIntentionalMixedCase(firstWordInRange(s, i, end)) {
			return s
		}
		if unicode.IsLower(r) {
			return s[:i] + string(unicode.ToUpper(r)) + s[i+size:]
		}
		return s
	}
	return s
}

func firstWordInRange(s string, start, end int) string {
	var b strings.Builder
	for i := start; i < end; {
		r, size := utf8.DecodeRuneInString(s[i:])
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			i += size
			continue
		}
		if b.Len() > 0 {
			break
		}
		if !unicode.IsSpace(r) {
			break
		}
		i += size
	}
	return b.String()
}

// wordHasIntentionalMixedCase matches pH, iPhone, iOS, eGFR-style tokens.
func wordHasIntentionalMixedCase(word string) bool {
	if word == "" {
		return false
	}
	runes := []rune(word)
	if len(runes) >= 2 && unicode.IsLower(runes[0]) && unicode.IsUpper(runes[1]) {
		return true
	}
	for j := 1; j < len(runes); j++ {
		if unicode.IsUpper(runes[j]) && unicode.IsLower(runes[j-1]) {
			return true
		}
	}
	return false
}

type photoEdgePhrase struct {
	phrase    string
	imageSide string // "left" or "right" on the photo
}

func rewritePhotoEdgeCheekCueVI(s string, swap bool) string {
	phrases := []photoEdgePhrase{
		{"má bên trái ảnh", "left"},
		{"má bên phải ảnh", "right"},
		{"má trái ảnh", "left"},
		{"má phải ảnh", "right"},
	}
	out := s
	for _, ep := range phrases {
		repl := userCheekFromImageSide(ep.imageSide, swap, false)
		out = replaceBoundedPhrase(out, ep.phrase, repl)
	}
	return strings.TrimSpace(out)
}

func rewritePhotoEdgeCheekCueEN(s string, swap bool) string {
	out := s
	whole := regexp.MustCompile(`(?i)cheek on the (left|right) side of the (image|photo)`)
	out = whole.ReplaceAllStringFunc(out, func(match string) string {
		sub := whole.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		side := "left"
		if strings.EqualFold(sub[1], "right") {
			side = "right"
		}
		return userCheekFromImageSide(side, swap, true)
	})
	return strings.TrimSpace(out)
}

// userCheekFromImageSide maps a photo-edge side to the user's anatomical cheek label.
func userCheekFromImageSide(imageSide string, swap, en bool) string {
	userLeft := imageSide == "left"
	if swap {
		userLeft = !userLeft
	}
	if userLeft {
		return userCheekPhrase("left_cheek", en)
	}
	return userCheekPhrase("right_cheek", en)
}

func replaceBoundedPhrase(s, phrase, replacement string) string {
	phrase = norm.NFC.String(phrase)
	re := regexp.MustCompile(`(?i)(^|[^\p{L}\p{M}])` + regexp.QuoteMeta(phrase) + `($|[^\p{L}\p{M}])`)
	return re.ReplaceAllString(s, `${1}`+replacement+`${2}`)
}

var (
	cheekAreaPairVI = regexp.MustCompile(`(?i)(^|[^\p{L}\p{M}])(vùng má)\s+(?:và|lẫn|cùng|với)\s+vùng má($|[^\p{L}\p{M}])`)
	cheekAreaPairEN = regexp.MustCompile(`(?i)(^|[^\p{L}\p{M}])((?:the\s+)?cheek area)\s+and\s+(?:the\s+)?cheek area($|[^\p{L}\p{M}])`)
)

// collapseCheekAreaPair turns "vùng má và vùng má" into "hai bên má" ("cheek area and cheek area" into "both cheeks"), keeping a leading capital.
func collapseCheekAreaPair(s string) string {
	pick := func(re *regexp.Regexp, lower, upper string) {
		s = re.ReplaceAllStringFunc(s, func(m string) string {
			sub := re.FindStringSubmatch(m)
			if len(sub) < 4 {
				return m
			}
			repl := lower
			if r, _ := utf8.DecodeRuneInString(sub[2]); unicode.IsUpper(r) {
				repl = upper
			}
			return sub[1] + repl + sub[3]
		})
	}
	s = norm.NFC.String(s)
	pick(cheekAreaPairVI, "hai bên má", "Hai bên má")
	pick(cheekAreaPairEN, "both cheeks", "Both cheeks")
	return s
}

func collapseDoubledCheekArea(s, repl string) string {
	s = collapseCheekAreaPair(s)
	double := repl + " " + repl
	for strings.Contains(s, double) {
		s = strings.ReplaceAll(s, double, repl)
	}
	if strings.HasPrefix(strings.ToLower(repl), "vùng") {
		s = strings.ReplaceAll(s, "vùng "+repl, repl)
	}
	return s
}

func capitalizeLeadingCheekArea(s, repl string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || repl == "" {
		return s
	}
	low := strings.ToLower(trimmed)
	if strings.HasPrefix(low, strings.ToLower(repl)) {
		return capitalizeFirst(trimmed)
	}
	return s
}

func userCheekPhrase(userZone string, en bool) string {
	switch strings.ToLower(strings.TrimSpace(userZone)) {
	case "left_cheek":
		if en {
			return "left cheek"
		}
		return "má trái"
	case "right_cheek":
		if en {
			return "right cheek"
		}
		return "má phải"
	default:
		return ""
	}
}

// ApplyCheekSideCopyAtSave polishes every user-visible check-in text field.
func ApplyCheekSideCopyAtSave(labels map[string]any, parsed *CoachStructuredOutput, photoCtx json.RawMessage, locale string) {
	if labels == nil {
		return
	}
	known := CheekSideKnown(dto.DecodePhotoContext(photoCtx))
	if k, ok := labels["cheek_side_known"].(bool); ok {
		known = k
	}
	en := strings.EqualFold(strings.TrimSpace(locale), "en")
	polish := func(s string) string {
		return polishCheekUserCopy(s, photoCtx, known, en)
	}
	for _, key := range []string{"situation_analysis", "concern_alignment", "photo_limited_note", "summary_notes"} {
		if v, ok := labels[key].(string); ok {
			labels[key] = polish(v)
		}
	}
	if raw, ok := labels["clarify_questions"].([]string); ok {
		for i := range raw {
			raw[i] = polish(raw[i])
		}
	}
	for _, key := range []string{"strengths", "routine_hints", "avoid_or_patch"} {
		if raw, ok := labels[key].([]string); ok {
			for i := range raw {
				raw[i] = polish(raw[i])
			}
		}
	}
	polishCareSuggestionsInLabels(labels, polish)
	polishImprovementsInLabels(labels, polish)
	polishProductGuidanceInLabels(labels, polish)
	if raw, ok := labels["visible_observations"].([]string); ok {
		for i := range raw {
			raw[i] = polish(raw[i])
		}
	}
	if notes, ok := labels["zone_notes"].([]dto.CoachZoneNote); ok {
		if known {
			for i := range notes {
				notes[i].Note = polish(notes[i].Note)
			}
		} else {
			polishUnknownCheekZoneNotesDTO(notes, en)
		}
		labels["zone_notes"] = notes
	}
	if sn, ok := labels["skin_score_notes"].(*dto.SkinCoachScoreNotes); ok && sn != nil {
		sn.Overall = polish(sn.Overall)
		sn.Hydration = polish(sn.Hydration)
		sn.Clarity = polish(sn.Clarity)
		sn.Barrier = polish(sn.Barrier)
		labels["skin_score_notes"] = sn
	}
	if parsed == nil {
		return
	}
	parsed.SituationAnalysis = polish(parsed.SituationAnalysis)
	parsed.ConcernAlignment = polish(parsed.ConcernAlignment)
	parsed.SummaryNotes = polish(parsed.SummaryNotes)
	for i := range parsed.Strengths {
		parsed.Strengths[i] = polish(parsed.Strengths[i])
	}
	for i := range parsed.RoutineHints {
		parsed.RoutineHints[i] = polish(parsed.RoutineHints[i])
	}
	for i := range parsed.AvoidOrPatch {
		parsed.AvoidOrPatch[i] = polish(parsed.AvoidOrPatch[i])
	}
	for i := range parsed.Improvements {
		parsed.Improvements[i].Tip = polish(parsed.Improvements[i].Tip)
		parsed.Improvements[i].Why = polish(parsed.Improvements[i].Why)
	}
	for i := range parsed.CareSuggestions {
		parsed.CareSuggestions[i].Step = polish(parsed.CareSuggestions[i].Step)
		parsed.CareSuggestions[i].Why = polish(parsed.CareSuggestions[i].Why)
		parsed.CareSuggestions[i].SafetyNote = polish(parsed.CareSuggestions[i].SafetyNote)
	}
	for i := range parsed.SafetyReminders {
		parsed.SafetyReminders[i] = polish(parsed.SafetyReminders[i])
	}
	parsed.MedicalDisclaimer = polish(parsed.MedicalDisclaimer)
	for i := range parsed.ProductGuidance {
		pg := &parsed.ProductGuidance[i]
		pg.Why = polish(pg.Why)
		pg.NameOrCategory = polish(pg.NameOrCategory)
		pg.HowToUse = polish(pg.HowToUse)
		pg.Caution = polish(pg.Caution)
		for j := range pg.Benefits {
			pg.Benefits[j] = polish(pg.Benefits[j])
		}
	}
	for i := range parsed.ProductSuggestions {
		ps := &parsed.ProductSuggestions[i]
		ps.Reason = polish(ps.Reason)
		ps.ProductName = polish(ps.ProductName)
		ps.HowToUse = polish(ps.HowToUse)
		ps.Caution = polish(ps.Caution)
		for j := range ps.Benefits {
			ps.Benefits[j] = polish(ps.Benefits[j])
		}
	}
}

func polishImprovementsInLabels(labels map[string]any, polish func(string) string) {
	raw, ok := labels["improvements"]
	if !ok || raw == nil {
		return
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return
	}
	var items []dto.CoachImprovementItem
	if json.Unmarshal(b, &items) != nil {
		return
	}
	for i := range items {
		items[i].Tip = polish(items[i].Tip)
		items[i].Why = polish(items[i].Why)
	}
	labels["improvements"] = items
}

func polishProductGuidanceInLabels(labels map[string]any, polish func(string) string) {
	raw, ok := labels["product_guidance"]
	if !ok || raw == nil {
		return
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return
	}
	var items []dto.ProductGuidanceItem
	if json.Unmarshal(b, &items) != nil {
		return
	}
	for i := range items {
		items[i].Why = polish(items[i].Why)
		items[i].NameOrCategory = polish(items[i].NameOrCategory)
		items[i].HowToUse = polish(items[i].HowToUse)
		items[i].Caution = polish(items[i].Caution)
		for j := range items[i].Benefits {
			items[i].Benefits[j] = polish(items[i].Benefits[j])
		}
	}
	labels["product_guidance"] = items
}

func polishCareSuggestionsInLabels(labels map[string]any, polish func(string) string) {
	raw, ok := labels["care_suggestions"]
	if !ok || raw == nil {
		return
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return
	}
	var items []CoachCareSuggestion
	if json.Unmarshal(b, &items) != nil {
		return
	}
	for i := range items {
		items[i].Step = polish(items[i].Step)
		items[i].Why = polish(items[i].Why)
		items[i].SafetyNote = polish(items[i].SafetyNote)
	}
	labels["care_suggestions"] = items
}

// SoftenStoredCheckInCopy is deprecated; use ApplyCheekSideCopyAtSave.
func SoftenStoredCheckInCopy(labels map[string]any, locale string) {
	ApplyCheekSideCopyAtSave(labels, nil, nil, locale)
}

// containsCheekSideWording reports trái/phải cheek or photo-edge cheek words.
func containsCheekSideWording(s string) bool {
	low := strings.ToLower(norm.NFC.String(s))
	for _, p := range []string{
		"má trái", "má phải", "má bên trái", "má bên phải",
		"má bên trái ảnh", "má bên phải ảnh",
		"left cheek", "right cheek",
	} {
		if strings.Contains(low, p) {
			return true
		}
	}
	return false
}
