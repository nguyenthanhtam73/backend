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

	out.SituationAnalysis = polishCheekUserCopy(out.SituationAnalysis, photoCtx, known, en)
	out.ConcernAlignment = polishCheekUserCopy(out.ConcernAlignment, photoCtx, known, en)

	if len(out.ZoneNotesRaw) > 0 {
		var items []map[string]any
		if json.Unmarshal(out.ZoneNotesRaw, &items) == nil {
			for i := range items {
				note, _ := items[i]["note"].(string)
				items[i]["note"] = polishCheekUserCopy(note, photoCtx, known, en)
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
	return rewritePhotoEdgeCheekCue(s, photoCtx, en)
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

func softenUnknownCheekSides(s string, en bool) string {
	repl := cheekAreaVI
	if en {
		repl = cheekAreaEN
	}
	out := norm.NFC.String(s)
	patterns := unknownSidePatterns(en)
	for _, p := range patterns {
		out = replaceBoundedPhrase(out, p, repl)
	}
	out = collapseDoubledCheekArea(out, repl)
	out = strings.TrimSpace(out)
	return capitalizeLeadingCheekArea(out, repl)
}

func unknownSidePatterns(en bool) []string {
	if en {
		return []string{
			"left side of the image", "right side of the image",
			"left side of the photo", "right side of the photo",
			"left cheek", "right cheek",
			"left-cheek", "right-cheek",
		}
	}
	return []string{
		"má bên trái ảnh", "má bên phải ảnh",
		"vùng má bên trái", "vùng má bên phải",
		"vùng má trái", "vùng má phải",
		"má bên trái", "má bên phải",
		"má trái", "má phải",
	}
}

func rewritePhotoEdgeCheekCue(s string, photoCtx json.RawMessage, en bool) string {
	out := norm.NFC.String(strings.TrimSpace(s))
	if out == "" {
		return out
	}
	swap := ShouldSwapCheeks(dto.DecodePhotoContext(photoCtx))
	if en {
		return rewritePhotoEdgeCheekCueEN(out, swap)
	}
	return rewritePhotoEdgeCheekCueVI(out, swap)
}

type photoEdgePhrase struct {
	phrase    string
	imageSide string // "left" or "right" on the photo
}

func rewritePhotoEdgeCheekCueVI(s string, swap bool) string {
	phrases := []photoEdgePhrase{
		{"má bên trái ảnh", "left"},
		{"má bên phải ảnh", "right"},
		{"bên trái ảnh", "left"},
		{"bên phải ảnh", "right"},
	}
	out := s
	for _, ep := range phrases {
		repl := userCheekFromImageSide(ep.imageSide, swap, false)
		out = replaceBoundedPhrase(out, ep.phrase, repl)
	}
	return strings.TrimSpace(out)
}

func rewritePhotoEdgeCheekCueEN(s string, swap bool) string {
	phrases := []photoEdgePhrase{
		{"left side of the image", "left"},
		{"right side of the image", "right"},
		{"left side of the photo", "left"},
		{"right side of the photo", "right"},
	}
	out := s
	for _, ep := range phrases {
		repl := userCheekFromImageSide(ep.imageSide, swap, true)
		out = replaceBoundedPhrase(out, ep.phrase, repl)
	}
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

// SoftenStoredCheckInCopy removes left/right cheek wording when cheek_side_known is false.
func SoftenStoredCheckInCopy(labels map[string]any, locale string) {
	if labels == nil {
		return
	}
	en := strings.EqualFold(strings.TrimSpace(locale), "en")
	unknown := json.RawMessage(nil)
	if known, ok := labels["cheek_side_known"].(bool); ok && known {
		return
	}
	for _, key := range []string{"situation_analysis", "concern_alignment", "photo_limited_note"} {
		if v, ok := labels[key].(string); ok {
			labels[key] = polishCheekUserCopy(v, unknown, false, en)
		}
	}
	if raw, ok := labels["clarify_questions"].([]string); ok {
		for i := range raw {
			raw[i] = polishCheekUserCopy(raw[i], unknown, false, en)
		}
	}
	if notes, ok := labels["zone_notes"].([]dto.CoachZoneNote); ok {
		for i := range notes {
			notes[i].Note = polishCheekUserCopy(notes[i].Note, unknown, false, en)
		}
		labels["zone_notes"] = notes
	}
	if sn, ok := labels["skin_score_notes"].(*dto.SkinCoachScoreNotes); ok && sn != nil {
		sn.Overall = polishCheekUserCopy(sn.Overall, unknown, false, en)
		sn.Hydration = polishCheekUserCopy(sn.Hydration, unknown, false, en)
		sn.Clarity = polishCheekUserCopy(sn.Clarity, unknown, false, en)
		sn.Barrier = polishCheekUserCopy(sn.Barrier, unknown, false, en)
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