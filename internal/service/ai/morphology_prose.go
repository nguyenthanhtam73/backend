package ai

import (
	"encoding/json"
	"strings"
)

// morphology_prose.go — bridge between free-text vision prose and the Go classifier.
//
// Vision passes today describe skin in prose instead of emitting MorphologyFeatures,
// so features are inferred from what the model actually wrote. That lets the same
// decision tree (morphology_classify.go) audit every pipeline's labels, and lets us
// fix contradictions ("không thấy đỏ sưng" + label "nốt đỏ sưng") before the labels
// reach routine/care logic, where a wrong group means wrong advice.

var negationMarkers = []string{"không", "khong", "chưa", "chua", " no ", " not ", "without", "khỏi"}

// splitProseClauses splits on sentence/comma boundaries only.
// It deliberately does NOT split on "hay"/"và" so "không thấy đỏ sưng hay mủ"
// keeps its negation attached to both cues.
func splitProseClauses(s string) []string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return nil
	}
	repl := strings.NewReplacer(".", "\n", ",", "\n", ";", "\n", "!", "\n", "?", "\n", "·", "\n", "—", "\n")
	parts := strings.Split(repl.Replace(s), "\n")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func clauseIsNegated(clause string) bool {
	padded := " " + clause + " "
	for _, n := range negationMarkers {
		if strings.Contains(padded, n) {
			return true
		}
	}
	return false
}

// proseHasPositiveCue reports a cue stated affirmatively somewhere in the prose.
func proseHasPositiveCue(prose string, needles ...string) bool {
	for _, clause := range splitProseClauses(prose) {
		if clauseIsNegated(clause) {
			continue
		}
		for _, n := range needles {
			if strings.Contains(clause, n) {
				return true
			}
		}
	}
	return false
}

// proseHasNegatedCue reports a cue explicitly denied ("không thấy đỏ sưng").
func proseHasNegatedCue(prose string, needles ...string) bool {
	for _, clause := range splitProseClauses(prose) {
		if !clauseIsNegated(clause) {
			continue
		}
		for _, n := range needles {
			if strings.Contains(clause, n) {
				return true
			}
		}
	}
	return false
}

var (
	cueRedSwollen  = []string{"đỏ sưng", "sưng đỏ", "viêm đỏ", "mụn viêm", "do sung", "inflamed", "swollen"}
	cueRedMild     = []string{"ửng đỏ", "đỏ hồng", "hơi đỏ", "hồng", "ung do", "do hong", "redness", "pink"}
	cuePus         = []string{"mủ", "đầu trắng", "mu ", "dau trang", "pus", "whitehead"}
	cueMilia       = []string{"milia"}
	cueRough       = []string{"sần sùi", "gồ ghề", "san sui", "go ghe", "không mịn đều", "texture không đều", "rough", "uneven surface"}
	cueSkinTag     = []string{"mụn thịt", "mun thit", "skin tag"}
	cueStalked     = []string{"có cuống", "co cuong", "mềm", "stalk", "floppy"}
	cueRaised      = []string{"nổi cao", "nổi lên", "noi cao", "nhô", "raised", "nổi rõ"}
	cueTinyBumps   = []string{"nốt nhỏ", "li ti", "not nho", "mụn ẩn", "mun an", "tiny bump", "small bump", "closed comedone"}
	cueUnderSkin   = []string{"dưới da", "duoi da", "under the skin", "under-skin"}
	cueRoundSmooth = []string{"tròn", "mịn", "tron", "min", "round", "smooth"}
	cueFlatPigment = []string{"thâm", "sắc tố", "nâu", "tham", "sac to", "nau", "dark mark", "pigment", "brown"}
	cueFlat        = []string{"phẳng", "phang", "flat"}
	cueCrease      = []string{"nếp ngang", "nếp gấp", "nep ngang", "nep gap", "crease"}
	cueOpenPore    = []string{"đầu đen", "lỗ đen", "mụn cồi", "dau den", "lo den", "mun coi", "blackhead", "open pore"}
	cueSkinColored = []string{"màu da", "mau da", "skin-colored", "skin coloured", "skin colored"}
)

// MorphologyFeaturesFromProse infers low-level features from vision prose.
// Unreadable cues stay "unknown" so the classifier can flag NeedsMoreInfo instead
// of inventing certainty.
func MorphologyFeaturesFromProse(prose, region string) MorphologyFeatures {
	f := MorphologyFeatures{
		Region:  normLower(region),
		Raised:  RaisedUnknown,
		Color:   ColorUnknown,
		Red:     RedUnknown,
		Pus:     PusUnknown,
		Shape:   ShapeUnknown,
		Density: DensityUnknown,
	}
	if strings.TrimSpace(prose) == "" {
		return f
	}

	switch {
	case proseHasPositiveCue(prose, cueRedSwollen...):
		f.Red = RedModerate
		f.Swollen = true
	case proseHasPositiveCue(prose, cueRedMild...):
		f.Red = RedMild
	case proseHasNegatedCue(prose, cueRedSwollen...) || proseHasNegatedCue(prose, cueRedMild...):
		f.Red = RedNone
	}

	switch {
	case proseHasPositiveCue(prose, cuePus...):
		f.Pus = PusWhiteheads
	case proseHasNegatedCue(prose, cuePus...):
		f.Pus = PusNone
	}

	if proseHasPositiveCue(prose, cueRaised...) || proseHasPositiveCue(prose, cueTinyBumps...) {
		f.Raised = RaisedYes
	}
	if proseHasPositiveCue(prose, cueFlat...) && !proseHasPositiveCue(prose, cueRaised...) {
		f.Raised = RaisedFlat
	}

	if proseHasPositiveCue(prose, cueSkinColored...) {
		f.Color = ColorSkin
	} else if proseHasPositiveCue(prose, cueFlatPigment...) && f.Raised != RaisedYes {
		f.Color = ColorBrown
	}

	// Shape — most specific first; rough/uneven beats round+smooth (texture case wins).
	switch {
	case proseHasPositiveCue(prose, cueCrease...):
		f.Shape = ShapeCrease
	case proseHasPositiveCue(prose, cueOpenPore...):
		f.Shape = ShapeOpenPore
	case proseHasPositiveCue(prose, cueRough...):
		f.Shape = ShapeRoughUneven
	case proseHasPositiveCue(prose, cueSkinTag...) && proseHasPositiveCue(prose, cueStalked...):
		f.Shape = ShapeStalkedSoft
	case proseHasPositiveCue(prose, cueRoundSmooth...):
		f.Shape = ShapeRoundSmooth
	}

	if proseHasPositiveCue(prose, cueMilia...) && f.Shape == ShapeUnknown {
		f.Shape = ShapeRoundSmooth
	}
	if proseHasPositiveCue(prose, cueUnderSkin...) && f.Raised == RaisedUnknown {
		f.Raised = RaisedYes
	}

	switch {
	case proseHasPositiveCue(prose, "dày đặc", "day dac", "dense", "khá nhiều", "nhiều nốt"):
		f.Density = DensityDense
	case proseHasPositiveCue(prose, "vài nốt", "vai not", "a few", "thưa"):
		f.Density = DensityFew
	}

	return f
}

// ProseDeniesRedness reports prose that explicitly says there is no redness/swelling.
func ProseDeniesRedness(prose string) bool {
	if proseHasPositiveCue(prose, cueRedSwollen...) || proseHasPositiveCue(prose, cueRedMild...) {
		return false
	}
	return proseHasNegatedCue(prose, cueRedSwollen...) || proseHasNegatedCue(prose, cueRedMild...)
}

// ProseMentionsSkinTagOnFace reports the classic mislabel: face bumps called mụn thịt.
func ProseMentionsSkinTagOnFace(prose string) bool {
	if !proseHasPositiveCue(prose, cueSkinTag...) {
		return false
	}
	low := strings.ToLower(prose)
	face := strings.Contains(low, "má") || strings.Contains(low, "cheek") ||
		strings.Contains(low, "trán") || strings.Contains(low, "forehead") ||
		strings.Contains(low, "cằm") || strings.Contains(low, "chin")
	offFace := strings.Contains(low, "cổ") || strings.Contains(low, "neck") ||
		strings.Contains(low, "nách") || strings.Contains(low, "axilla") ||
		strings.Contains(low, "mí") || strings.Contains(low, "eyelid")
	return face && !offFace
}

// RewriteSkinTagOnFace replaces face "mụn thịt" wording with the correct group.
func RewriteSkinTagOnFace(s, locale string) string {
	if strings.TrimSpace(s) == "" {
		return s
	}
	replacement := "trông giống mụn ẩn hoặc milia"
	if strings.EqualFold(strings.TrimSpace(locale), "en") {
		replacement = "look like closed comedones or milia"
	}
	out := s
	for _, phrase := range []string{
		"trông giống mụn thịt", "đây trông giống mụn thịt", "là mụn thịt", "mụn thịt",
		"look like skin tags", "looks like skin tags", "skin tags", "skin tag",
	} {
		out = replaceCaseInsensitive(out, phrase, replacement)
	}
	return out
}

func replaceCaseInsensitive(haystack, needle, replacement string) string {
	if needle == "" {
		return haystack
	}
	var b strings.Builder
	low := strings.ToLower(haystack)
	lowNeedle := strings.ToLower(needle)
	for {
		i := strings.Index(low, lowNeedle)
		if i < 0 {
			b.WriteString(haystack)
			return b.String()
		}
		b.WriteString(haystack[:i])
		b.WriteString(replacement)
		haystack = haystack[i+len(needle):]
		low = low[i+len(lowNeedle):]
	}
}

// ---------------------------------------------------------------------------
// Check-in vision JSON sanitizing (same guarantees as the admin aligner)
// ---------------------------------------------------------------------------

// checkInVisionPayload MUST mirror every field in VisionObservationSchemaBlock:
// SanitizeCheckInVisionJSON re-marshals from this struct, so any schema key missing here
// would be silently dropped before the coach ever sees it.
type checkInVisionPayload struct {
	PhotoAssessment json.RawMessage `json:"photo_assessment"`
	VisibleObservations []string                 `json:"visible_observations"`
	ZoneObservations    []checkInZoneObservation `json:"zone_observations,omitempty"`
	TextureAndOilCues   string                   `json:"texture_and_oil_cues"`
	RednessCues         string                   `json:"redness_or_discoloration_cues"`
	UncertaintyNote     string                   `json:"uncertainty_note"`
}

// checkInZoneObservation is one zone the vision pass actually saw, with how
// visible the sign is. Missing from this struct means SanitizeCheckInVisionJSON
// would drop the key before the coach sees it.
type checkInZoneObservation struct {
	Zone     string `json:"zone"`
	Cue      string `json:"cue"`
	Severity string `json:"severity"`
}

func rewriteVisionVietnamese(p *checkInVisionPayload) bool {
	changed := false
	clean := func(s string) string {
		next := ToVietnameseSkinWords(applyTypos(s))
		if next != s {
			changed = true
		}
		return next
	}
	if obj, ok := parsePhotoAssessmentObject(p.PhotoAssessment); ok {
		nextLighting := clean(obj.Lighting)
		nextAngle := clean(obj.AngleClarity)
		nextLim := clean(obj.Limitations)
		if nextLighting != obj.Lighting || nextAngle != obj.AngleClarity || nextLim != obj.Limitations {
			obj.Lighting = nextLighting
			obj.AngleClarity = nextAngle
			obj.Limitations = nextLim
			p.PhotoAssessment = marshalPhotoAssessmentObject(obj)
		}
	}
	for i, b := range p.VisibleObservations {
		p.VisibleObservations[i] = clean(b)
	}
	for i, z := range p.ZoneObservations {
		p.ZoneObservations[i].Cue = clean(z.Cue)
	}
	p.TextureAndOilCues = clean(p.TextureAndOilCues)
	p.RednessCues = clean(p.RednessCues)
	p.UncertaintyNote = clean(p.UncertaintyNote)
	return changed
}

// SanitizeCheckInVisionJSON fixes morphology mislabels in the check-in vision JSON
// before it reaches the coach, so care advice is not built on a wrong group.
// Returns the (possibly rewritten) JSON and whether anything changed.
func SanitizeCheckInVisionJSON(raw, locale string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return raw, false
	}
	var payload checkInVisionPayload
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil {
		return raw, false
	}

	changed := false
	if !strings.EqualFold(strings.TrimSpace(locale), "en") {
		if rewriteVisionVietnamese(&payload) {
			changed = true
		}
	}

	// Check each field on its own: joining them with spaces would let a "không …" in a
	// later field land in the same clause as an earlier cue and silently negate it.
	for i, b := range payload.VisibleObservations {
		if ProseMentionsSkinTagOnFace(b) {
			payload.VisibleObservations[i] = RewriteSkinTagOnFace(b, locale)
			changed = true
		}
	}
	for i, z := range payload.ZoneObservations {
		if ProseMentionsSkinTagOnFace(z.Cue) {
			payload.ZoneObservations[i].Cue = RewriteSkinTagOnFace(z.Cue, locale)
			changed = true
		}
	}
	if ProseMentionsSkinTagOnFace(payload.TextureAndOilCues) {
		payload.TextureAndOilCues = RewriteSkinTagOnFace(payload.TextureAndOilCues, locale)
		changed = true
	}

	// Bullets that deny redness must not also carry inflamed-bump wording.
	for i, b := range payload.VisibleObservations {
		if ProseDeniesRedness(b) && proseHasPositiveCue(b, "nốt đỏ sưng", "not do sung", "red swollen") {
			payload.VisibleObservations[i] = replaceCaseInsensitive(
				replaceCaseInsensitive(b, "nốt đỏ sưng", "nốt nhỏ nổi cao"),
				"red swollen bumps", "small raised bumps",
			)
			changed = true
		}
	}
	for i, z := range payload.ZoneObservations {
		if ProseDeniesRedness(z.Cue) && proseHasPositiveCue(z.Cue, "nốt đỏ sưng", "not do sung", "red swollen") {
			payload.ZoneObservations[i].Cue = replaceCaseInsensitive(
				replaceCaseInsensitive(z.Cue, "nốt đỏ sưng", "nốt nhỏ nổi cao"),
				"red swollen bumps", "small raised bumps",
			)
			changed = true
		}
	}

	if !changed {
		return raw, false
	}
	out, err := json.Marshal(payload)
	if err != nil {
		return raw, false
	}
	return string(out), true
}

// CheckInVisionPhotoLimited reports whether the vision pass flagged a photo problem
// (blurry / dark / cropped) plus the note explaining it.
func CheckInVisionPhotoLimited(raw string) (limited bool, note string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false, ""
	}
	var payload checkInVisionPayload
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil {
		return false, ""
	}
	lim := ""
	if obj, ok := parsePhotoAssessmentObject(payload.PhotoAssessment); ok {
		lim = strings.TrimSpace(obj.Limitations)
	}
	unc := strings.TrimSpace(payload.UncertaintyNote)
	note = lim
	if note == "" {
		note = unc
	}
	if note == "" {
		return false, ""
	}
	// Same needles and join as PhotoNoteTag. A note that does not name a photo
	// problem (tag other / none) is not limited.
	if !photoNoteHasProblemKeyword(lim, unc) {
		return false, ""
	}
	return true, note
}

// Vision makeup_filter values (photo_assessment.makeup_filter).
const (
	MakeupFilterNone          = "none"
	MakeupFilterLightOrUnsure = "light_or_unsure"
	MakeupFilterClear         = "clear"
)

// PhotoLimitedReasonMakeupFilter tags limited photos where filter/makeup blocked texture.
const PhotoLimitedReasonMakeupFilter = "makeup_filter"

// visionMakeupFilter reads photo_assessment.makeup_filter from check-in vision JSON.
// Missing or invalid => "" (callers treat as unchanged legacy behaviour).
func visionMakeupFilter(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var payload checkInVisionPayload
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil {
		return ""
	}
	return parseMakeupFilterJSONValue(photoAssessmentMakeupFilterRaw(payload.PhotoAssessment))
}

// ClarifyRetakeLine is the single user-facing retake ask for clarify_questions (max 1).
func ClarifyRetakeLine(limitedReason, locale string) string {
	if strings.TrimSpace(limitedReason) == PhotoLimitedReasonMakeupFilter {
		if strings.EqualFold(strings.TrimSpace(locale), "en") {
			return "Wash off makeup, turn off filters, then retake one front photo."
		}
		return "Rửa mặt sạch, tắt filter rồi chụp lại 1 ảnh chính diện nhé."
	}
	tips := RetakePhotoTips(locale)
	if len(tips) == 0 {
		return ""
	}
	return tips[0]
}

// ClarifyRetakeTips returns at most one retake line for poor/limited photos.
func ClarifyRetakeTips(limitedReason, locale string) []string {
	if line := strings.TrimSpace(ClarifyRetakeLine(limitedReason, locale)); line != "" {
		return []string{line}
	}
	return nil
}

// RetakePhotoTips returns short retake instructions when photo quality is insufficient.
// For clarify_questions use the first line only (one front-facing retake — no side-light
// or extra angled shots). Full slice is also joined into photo_evidence copy.
func RetakePhotoTips(locale string) []string {
	if strings.EqualFold(strings.TrimSpace(locale), "en") {
		return []string{
			"Retake one clear front-facing photo in daylight near a window — no filter, no flash.",
			"Hold still so the photo is not blurry.",
		}
	}
	return []string{
		"Chụp lại 1 ảnh chính diện, đủ sáng tự nhiên — không filter, không flash.",
		"Giữ tay chắc cho ảnh khỏi mờ.",
	}
}
