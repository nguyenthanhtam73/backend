package ai

import (
	"encoding/json"
	"regexp"
	"strings"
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

	out.SituationAnalysis = polishCheekUserCopy(out.SituationAnalysis, known, en, "")
	out.ConcernAlignment = polishCheekUserCopy(out.ConcernAlignment, known, en, "")

	if len(out.ZoneNotesRaw) > 0 {
		var items []map[string]any
		if json.Unmarshal(out.ZoneNotesRaw, &items) == nil {
			for i := range items {
				zone, _ := items[i]["zone"].(string)
				note, _ := items[i]["note"].(string)
				items[i]["note"] = polishCheekUserCopy(note, known, en, zone)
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
				obj[k] = polishCheekUserCopy(v, known, en, "")
			}
			if b, err := json.Marshal(obj); err == nil {
				out.SkinScoreNotesRaw = b
			}
		}
	}
}

func polishCheekUserCopy(s string, known, en bool, userZoneKey string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	if !known {
		return softenUnknownCheekSides(s, en)
	}
	if userZoneKey != "" {
		return rewritePhotoEdgeCheekCue(s, userZoneKey, en)
	}
	return rewritePhotoEdgeCheekCue(s, "", en)
}

// userFacingZoneNote builds fallback / cue text from a vision cue and stored user zone.
func userFacingZoneNote(cue, userZone string, photoCtx json.RawMessage, locale string) string {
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
	body := polishCheekUserCopy(cue, CheekSideKnown(dto.DecodePhotoContext(photoCtx)), en, userZone)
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

func softenUnknownCheekSides(s string, en bool) string {
	repl := cheekAreaVI
	if en {
		repl = cheekAreaEN
	}
	// Longest phrases first (NFC, case-insensitive pass preserves non-matched case).
	patterns := []string{
		`má bên trái ảnh`, `má bên phải ảnh`,
		`vùng má bên trái`, `vùng má bên phải`,
		`vùng má trái`, `vùng má phải`,
		`má bên trái`, `má bên phải`,
		`má trái`, `má phải`,
		`left cheek`, `right cheek`,
		`left-cheek`, `right-cheek`,
	}
	out := norm.NFC.String(s)
	for _, p := range patterns {
		re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(p))
		out = re.ReplaceAllString(out, repl)
	}
	out = collapseDoubledCheekArea(out, repl)
	out = strings.ReplaceAll(out, repl+" "+repl, repl)
	out = strings.ReplaceAll(out, repl+repl, repl)
	return strings.TrimSpace(out)
}

func collapseDoubledCheekArea(s, repl string) string {
	double := repl + " " + repl
	for strings.Contains(s, double) {
		s = strings.ReplaceAll(s, double, repl)
	}
	if strings.HasPrefix(strings.ToLower(repl), "vùng") {
		s = strings.ReplaceAll(s, "vùng "+repl, repl)
	}
	return s
}

func rewritePhotoEdgeCheekCue(s, userZoneKey string, en bool) string {
	out := norm.NFC.String(s)
	edgePatterns := []string{
		`má bên trái ảnh`, `má bên phải ảnh`,
		`bên trái ảnh`, `bên phải ảnh`,
	}
	for _, p := range edgePatterns {
		re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(p))
		out = re.ReplaceAllString(out, cheekAreaVI)
	}
	if userZoneKey == "" {
		return strings.TrimSpace(out)
	}
	userPhrase := userCheekPhrase(userZoneKey, en)
	if userPhrase == "" {
		return strings.TrimSpace(out)
	}
	for _, p := range []string{cheekAreaVI, cheekAreaEN, "má"} {
		re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(p))
		if re.MatchString(out) {
			out = re.ReplaceAllString(out, userPhrase)
			break
		}
	}
	return strings.TrimSpace(out)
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

// SoftenStoredCheckInCopy removes left/right cheek wording when cheek_side_known is false.
func SoftenStoredCheckInCopy(labels map[string]any, locale string) {
	if labels == nil {
		return
	}
	en := strings.EqualFold(strings.TrimSpace(locale), "en")
	for _, key := range []string{"situation_analysis", "concern_alignment", "photo_limited_note"} {
		if v, ok := labels[key].(string); ok {
			labels[key] = polishCheekUserCopy(v, false, en, "")
		}
	}
	if raw, ok := labels["clarify_questions"].([]string); ok {
		for i := range raw {
			raw[i] = polishCheekUserCopy(raw[i], false, en, "")
		}
	}
	if notes, ok := labels["zone_notes"].([]dto.CoachZoneNote); ok {
		for i := range notes {
			notes[i].Note = polishCheekUserCopy(notes[i].Note, false, en, notes[i].Zone)
		}
		labels["zone_notes"] = notes
	}
	if sn, ok := labels["skin_score_notes"].(*dto.SkinCoachScoreNotes); ok && sn != nil {
		sn.Overall = polishCheekUserCopy(sn.Overall, false, en, "")
		sn.Hydration = polishCheekUserCopy(sn.Hydration, false, en, "")
		sn.Clarity = polishCheekUserCopy(sn.Clarity, false, en, "")
		sn.Barrier = polishCheekUserCopy(sn.Barrier, false, en, "")
		labels["skin_score_notes"] = sn
	}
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

func containsOnlyCheekArea(s string) bool {
	low := strings.ToLower(strings.TrimSpace(s))
	return strings.Contains(low, cheekAreaVI) && !containsCheekSideWording(s)
}
