package ai

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dadiary/backend/internal/dto"
)

const (
	PhotoLimitedReasonFaceCount   = "face_count"
	PhotoLimitedReasonOcclusion   = "occlusion"
	PhotoLimitedReasonFraming     = "framing"
	PhotoLimitedReasonLighting    = "lighting"
	PhotoLimitedReasonSharpness   = "sharpness"
	PhotoLimitedReasonCompression = "compression"
)

type onboardingPhotoAssessmentParsed struct {
	faceCount       *int
	faceFrontalFull string
	faceInFrame     string
	occlusion       string
	occlusionCause  string
	lighting        string
	sharpness       string
	compression     string
	filter          string
	makeupFilter    string
}

func (p onboardingPhotoAssessmentParsed) toDTO() *dto.OnboardingPhotoQualityChecks {
	if p.faceCount == nil && p.faceFrontalFull == "" && p.faceInFrame == "" && p.occlusion == "" && p.occlusionCause == "" && p.lighting == "" &&
		p.sharpness == "" && p.compression == "" && p.filter == "" && p.makeupFilter == "" {
		return nil
	}
	out := &dto.OnboardingPhotoQualityChecks{
		FaceFrontalFull: p.faceFrontalFull,
		FaceInFrame:     p.faceInFrame,
		Occlusion:       p.occlusion,
		OcclusionCause:  p.occlusionCause,
		Lighting:        p.lighting,
		Sharpness:       p.sharpness,
		Compression:     p.compression,
		Filter:          p.filter,
		MakeupFilter:    p.makeupFilter,
	}
	if p.faceCount != nil {
		out.FaceCount = new(int)
		*out.FaceCount = *p.faceCount
	}
	return out
}

func parseOnboardingPhotoAssessment(raw json.RawMessage) onboardingPhotoAssessmentParsed {
	var out onboardingPhotoAssessmentParsed
	if _, ok := parsePhotoAssessmentObject(raw); !ok {
		return out
	}
	var fields struct {
		FaceCount       json.RawMessage `json:"face_count"`
		FaceFrontalFull json.RawMessage `json:"face_frontal_full"`
		FaceInFrame     json.RawMessage `json:"face_in_frame"`
		Occlusion       json.RawMessage `json:"occlusion"`
		OcclusionCause  json.RawMessage `json:"occlusion_cause"`
		Lighting        json.RawMessage `json:"lighting"`
		Sharpness       json.RawMessage `json:"sharpness"`
		Compression     json.RawMessage `json:"compression"`
		Filter          json.RawMessage `json:"filter"`
		MakeupFilter    json.RawMessage `json:"makeup_filter"`
	}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return out
	}
	out.faceCount = parsePhotoAssessmentInt(fields.FaceCount)
	out.faceFrontalFull = parsePhotoAssessmentEnum(fields.FaceFrontalFull)
	out.faceInFrame = parsePhotoAssessmentEnum(fields.FaceInFrame)
	out.occlusion = parsePhotoAssessmentEnum(fields.Occlusion)
	out.occlusionCause = parsePhotoAssessmentEnum(fields.OcclusionCause)
	out.lighting = parsePhotoAssessmentEnum(fields.Lighting)
	out.sharpness = parsePhotoAssessmentEnum(fields.Sharpness)
	out.compression = parsePhotoAssessmentEnum(fields.Compression)
	out.filter = parsePhotoAssessmentEnum(fields.Filter)
	out.makeupFilter = parseMakeupFilterJSONValue(fields.MakeupFilter)
	return out
}

func parsePhotoAssessmentInt(raw json.RawMessage) *int {
	raw = bytesTrim(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var quoted string
	if err := json.Unmarshal(raw, &quoted); err == nil {
		quoted = strings.TrimSpace(quoted)
		if quoted == "" {
			return nil
		}
		if i, err := strconv.Atoi(quoted); err == nil {
			return &i
		}
		return nil
	}
	var n int
	if err := json.Unmarshal(raw, &n); err == nil {
		return &n
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err == nil {
		i := int(f)
		return &i
	}
	return nil
}

func parsePhotoAssessmentEnum(raw json.RawMessage) string {
	if len(bytesTrim(raw)) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return normLower(strings.TrimSpace(s))
}

func bytesTrim(b json.RawMessage) json.RawMessage {
	return json.RawMessage(strings.TrimSpace(string(b)))
}

type onboardingPhotoGateDecision struct {
	Reason string
	Tip    string
}

func gateOnboardingPhotoAssessment(parsed onboardingPhotoAssessmentParsed, locale string) (onboardingPhotoGateDecision, bool) {
	type rule struct {
		reason string
		ok     func() bool
		tip    func() string
	}
	rules := []rule{
		{
			reason: PhotoLimitedReasonFaceCount,
			ok: func() bool {
				if parsed.faceCount == nil {
					return false
				}
				return *parsed.faceCount == 0 || *parsed.faceCount >= 2
			},
			tip: func() string {
				if parsed.faceCount != nil && *parsed.faceCount == 0 {
					return onboardingPhotoGateTip(locale, "face_count_zero")
				}
				return onboardingPhotoGateTip(locale, "face_count_multi")
			},
		},
		{
			reason: PhotoLimitedReasonOcclusion,
			ok:     func() bool { return parsed.occlusion == "major" },
			tip: func() string {
				if parsed.occlusionCause == "glasses_glare" {
					return onboardingPhotoGateTip(locale, "occlusion_glasses_glare")
				}
				return onboardingPhotoGateTip(locale, "occlusion")
			},
		},
		{
			reason: PhotoLimitedReasonFraming,
			ok: func() bool {
				return parsed.faceFrontalFull == "no" || parsed.faceInFrame == "cropped"
			},
			tip: func() string {
				if parsed.faceInFrame == "cropped" && parsed.faceFrontalFull != "no" {
					return onboardingPhotoGateTip(locale, "framing_crop")
				}
				if parsed.faceFrontalFull == "no" {
					return onboardingPhotoGateTip(locale, "framing")
				}
				if parsed.faceInFrame == "cropped" {
					return onboardingPhotoGateTip(locale, "framing_crop")
				}
				return onboardingPhotoGateTip(locale, "framing")
			},
		},
		{
			reason: PhotoLimitedReasonLighting,
			ok: func() bool {
				switch parsed.lighting {
				case "backlit", "overexposed", "dim":
					return true
				default:
					return false
				}
			},
			tip: func() string { return onboardingPhotoGateTip(locale, "lighting_"+parsed.lighting) },
		},
		{
			reason: PhotoLimitedReasonSharpness,
			ok:     func() bool { return parsed.sharpness == "blurry" },
			tip:    func() string { return onboardingPhotoGateTip(locale, "sharpness") },
		},
		{
			reason: PhotoLimitedReasonCompression,
			ok:     func() bool { return parsed.compression == "heavy" },
			tip:    func() string { return onboardingPhotoGateTip(locale, "compression") },
		},
	}
	for _, r := range rules {
		if r.ok() {
			return onboardingPhotoGateDecision{Reason: r.reason, Tip: r.tip()}, true
		}
	}
	return onboardingPhotoGateDecision{}, false
}

func evaluateOnboardingPhotoAssessmentGate(parsed onboardingPhotoAssessmentParsed, locale string) (limitedReason string, insufficient bool, tips []string, softMakeupTip string) {
	if dec, gated := gateOnboardingPhotoAssessment(parsed, locale); gated {
		insufficient = true
		limitedReason = dec.Reason
		tips = appendOnboardingPhotoGateTips(tips, dec.Tip)
	}
	if photoAssessmentBeautyFilterActive(parsed.filter) {
		insufficient = true
		if limitedReason == "" {
			limitedReason = PhotoLimitedReasonBeautyFilter
		}
		tips = appendOnboardingPhotoGateTips(tips, onboardingPhotoGateTip(locale, "filter_beauty"))
		recordOnboardingPhotoGateBlock("filter_beauty")
	}
	if photoAssessmentMakeupBlocks(parsed.makeupFilter) {
		insufficient = true
		if limitedReason == "" {
			limitedReason = PhotoLimitedReasonMakeupFilter
		}
		tips = appendOnboardingPhotoGateTips(tips, onboardingPhotoGateTip(locale, "makeup_retake"))
		recordOnboardingPhotoGateBlock("makeup_clear")
	}
	if !insufficient && photoAssessmentMakeupSoftTip(parsed.makeupFilter) {
		softMakeupTip = onboardingPhotoGateTip(locale, "makeup_soft")
		recordOnboardingPhotoGateBlock("makeup_soft_tip")
	}
	return limitedReason, insufficient, tips, softMakeupTip
}

func photoAssessmentBeautyFilterActive(filter string) bool {
	f := normLower(strings.TrimSpace(filter))
	return f != "" && f != "none"
}

func photoAssessmentMakeupBlocks(makeup string) bool {
	return normLower(strings.TrimSpace(makeup)) == MakeupFilterClear
}

func photoAssessmentMakeupSoftTip(makeup string) bool {
	return normLower(strings.TrimSpace(makeup)) == MakeupFilterLightOrUnsure
}

func onboardingResponseHasLightMakeupUnsure(out *dto.OnboardingSkinAnalyzeResponse) bool {
	if out == nil || out.PhotoQuality.Checks == nil {
		return false
	}
	return normLower(strings.TrimSpace(out.PhotoQuality.Checks.MakeupFilter)) == MakeupFilterLightOrUnsure
}

func onboardingPhotoGateTip(locale, key string) string {
	en := strings.EqualFold(strings.TrimSpace(locale), "en")
	switch key {
	case "face_count_zero":
		if en {
			return "Retake so your face is clearly visible."
		}
		return "Chụp lại để thấy rõ khuôn mặt của bạn."
	case "occlusion_glasses_glare":
		if en {
			return "Remove your glasses or tilt slightly to avoid glare."
		}
		return "Tháo kính hoặc nghiêng nhẹ để tránh lóa."
	case "face_count_multi":
		if en {
			return "Use one person with a clear face in the photo."
		}
		return "Chỉ chụp 1 người, thấy rõ khuôn mặt."
	case "occlusion":
		if en {
			return "Remove masks, hands, or hair covering your face."
		}
		return "Bỏ khẩu trang, tay hoặc tóc che mặt."
	case "framing_crop":
		if en {
			return "Fit your whole face in the frame."
		}
		return "Đưa cả khuôn mặt vào khung."
	case "framing":
		if en {
			return "Fit your whole face in frame and look straight at the camera."
		}
		return "Đưa cả khuôn mặt vào khung, nhìn thẳng camera."
	case "filter_heavy":
		if en {
			return "Turn off beauty filters and retake a natural photo."
		}
		return "Tắt filter làm đẹp rồi chụp lại ảnh tự nhiên."
	case "filter_beauty":
		if en {
			return "Turn off beauty filters and retake."
		}
		return "Tắt filter làm đẹp rồi chụp lại."
	case "makeup_retake":
		if en {
			return "Remove makeup and retake so your skin shows clearly."
		}
		return "Tẩy trang rồi chụp lại để thấy rõ da."
	case "makeup_soft":
		if en {
			return "If you can, remove makeup and retake so Bé Da can read your skin more clearly."
		}
		return "Nếu được, bạn tẩy trang rồi chụp lại để Bé Da đọc da rõ hơn."
	case "pixel_overexposed":
		if en {
			return "Avoid harsh glare; use soft, even light."
		}
		return "Tránh chỗ quá chói, chụp nơi sáng dịu."
	case "pixel_color_cast":
		if en {
			return "Turn off colored lights and use white light."
		}
		return "Tắt đèn màu, chụp dưới ánh sáng trắng."
	case "pixel_blocky":
		if en {
			return "Retake with the camera; avoid compressed images or screenshots."
		}
		return "Chụp lại bằng camera, đừng gửi ảnh đã nén hay chụp màn hình."
	case "lighting_backlit":
		if en {
			return "Avoid backlighting; turn your face toward the light."
		}
		return "Tránh ngược sáng, quay mặt về phía nguồn sáng."
	case "lighting_overexposed":
		if en {
			return "Lower the brightness and avoid direct flash on your face."
		}
		return "Giảm sáng, tránh đèn flash chiếu thẳng."
	case "lighting_dim":
		if en {
			return "Take the photo somewhere brighter."
		}
		return "Chụp nơi đủ sáng hơn."
	case "sharpness":
		if en {
			return "Hold the phone steady and retake for a sharper photo."
		}
		return "Giữ máy chắc tay, chụp lại cho nét."
	case "compression":
		if en {
			return "Use the original photo from your camera, not a heavily compressed copy."
		}
		return "Dùng ảnh gốc từ camera, không dùng ảnh đã nén."
	default:
		return ""
	}
}

func averageOnboardingNoIssuesSummary(locale string) string {
	if strings.EqualFold(strings.TrimSpace(locale), "en") {
		return "Bé Da doesn't see anything standing out in this photo, but it isn't very clear, so something may be missed."
	}
	return "Trên ảnh này Bé Da chưa thấy vấn đề nổi bật, nhưng ảnh chưa thật rõ nên có thể bỏ sót."
}

var onboardingPhotoPraiseSubstrings = []string{
	"không tì vết", "mịn màng", "rất mịn", "khá mịn", "đều màu", "hoàn hảo", "rất khỏe",
	"very smooth", "flawless", "perfect skin", "very healthy", "even tone",
}

var onboardingPraiseNegationPhrases = []string{
	"chưa thật", "không còn", "no longer", "isn't", "aren't", "chưa", "chẳng", "không", "not",
}

func shouldDropOnboardingPraiseSentence(sentence string) bool {
	sentence = strings.TrimSpace(sentence)
	if sentence == "" {
		return false
	}
	low := strings.ToLower(sentence)
	for _, sub := range onboardingPhotoPraiseSubstrings {
		offset := 0
		chunk := low
		for {
			idx := strings.Index(chunk, sub)
			if idx < 0 {
				break
			}
			absStart := offset + idx
			if sub == "không tì vết" {
				return true
			}
			if !onboardingPraiseOccurrenceNegated(low, absStart) {
				return true
			}
			step := idx + len(sub)
			offset += step
			chunk = low[offset:]
		}
	}
	return false
}

func onboardingPraiseOccurrenceNegated(low string, praiseByteStart int) bool {
	negEnd, ok := closestNegationEndBefore(low, praiseByteStart)
	if !ok {
		return false
	}
	between := low[negEnd:praiseByteStart]
	if onboardingPraiseClauseBreakInBetween(between) {
		return false
	}
	if onboardingPraiseWordCountBetween(between) > 2 {
		return false
	}
	return true
}

func closestNegationEndBefore(low string, beforeByte int) (int, bool) {
	if beforeByte <= 0 {
		return 0, false
	}
	region := low[:beforeByte]
	bestEnd := -1
	for _, phrase := range onboardingPraiseNegationPhrases {
		start := 0
		for {
			idx := strings.Index(region[start:], phrase)
			if idx < 0 {
				break
			}
			abs := start + idx
			end := abs + len(phrase)
			if end > beforeByte {
				break
			}
			if negationWholeWordAt(low, abs, end) {
				if end > bestEnd {
					bestEnd = end
				}
			}
			start = abs + 1
			if start >= len(region) {
				break
			}
		}
	}
	if bestEnd < 0 {
		return 0, false
	}
	return bestEnd, true
}

func negationWholeWordAt(low string, start, end int) bool {
	if start < 0 || end > len(low) || start >= end {
		return false
	}
	if start > 0 && praiseWordChar(low, start-1) {
		return false
	}
	if end < len(low) && praiseWordChar(low, end) {
		return false
	}
	return true
}

func praiseWordChar(s string, byteIdx int) bool {
	if byteIdx < 0 || byteIdx >= len(s) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s[byteIdx:])
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' // isn't
}

func onboardingPraiseClauseBreakInBetween(between string) bool {
	between = strings.TrimSpace(between)
	if between == "" {
		return false
	}
	if strings.ContainsAny(between, ",;:–—") {
		return true
	}
	if strings.Contains(between, "-") {
		if strings.Contains(between, " - ") || strings.HasPrefix(between, "-") || strings.HasSuffix(between, "-") {
			return true
		}
	}
	lower := strings.ToLower(between)
	for _, w := range []string{"nhưng", "và", "but", "and"} {
		if praiseContainsWholeWord(lower, w) {
			return true
		}
	}
	return false
}

func praiseContainsWholeWord(text, word string) bool {
	pad := " " + strings.ToLower(strings.TrimSpace(text)) + " "
	w := " " + strings.ToLower(word) + " "
	return strings.Contains(pad, w)
}

func onboardingPraiseWordCountBetween(between string) int {
	between = strings.TrimSpace(between)
	if between == "" {
		return 0
	}
	return len(strings.Fields(between))
}

func textHasUnnegatedOnboardingPraise(text string) bool {
	for _, s := range splitOnboardingCoachSentences(text) {
		if shouldDropOnboardingPraiseSentence(s) {
			return true
		}
	}
	return false
}

func filterOnboardingPraiseProse(text string) string {
	sents := splitOnboardingCoachSentences(text)
	var kept []string
	for _, s := range sents {
		if !shouldDropOnboardingPraiseSentence(s) {
			kept = append(kept, s)
		}
	}
	return joinOnboardingCoachSentences(kept)
}

func filterOnboardingPraiseVisualLines(lines []string) []string {
	if len(lines) == 0 {
		return lines
	}
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if !shouldDropOnboardingPraiseSentence(line) {
			out = append(out, line)
		}
	}
	return out
}

func onboardingAveragePhotoNoIssues(vision *dto.OnboardingSkinAnalyzeResponse) bool {
	if vision == nil || !vision.PhotoQuality.Sufficient {
		return false
	}
	if normLower(vision.PhotoQuality.ModelPhotoQuality) != "average" {
		return false
	}
	return len(vision.Issues) == 0
}

func averageOnboardingCoachPraiseFallback(locale string) string {
	if strings.EqualFold(strings.TrimSpace(locale), "en") {
		return "The photo is not very clear, so Bé Da might miss something — try retaking it somewhere brighter so we can read your skin more closely."
	}
	return "Ảnh chưa thật rõ nên Bé Da có thể bỏ sót, bạn thử chụp lại nơi đủ sáng để Bé Da đọc kỹ hơn nhé."
}

func isDecimalPeriodBetweenDigits(text string, dotIdx int) bool {
	if dotIdx <= 0 || dotIdx >= len(text)-1 {
		return false
	}
	return text[dotIdx-1] >= '0' && text[dotIdx-1] <= '9' && text[dotIdx+1] >= '0' && text[dotIdx+1] <= '9'
}

func splitOnboardingCoachSentences(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	var out []string
	start := 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == '\n' {
			if seg := strings.TrimSpace(text[start:i]); seg != "" {
				out = append(out, seg)
			}
			start = i + 1
			continue
		}
		if c == '.' || c == '!' || c == '?' {
			if c == '.' && isDecimalPeriodBetweenDigits(text, i) {
				continue
			}
			if seg := strings.TrimSpace(text[start : i+1]); seg != "" {
				out = append(out, seg)
			}
			start = i + 1
		}
	}
	if seg := strings.TrimSpace(text[start:]); seg != "" {
		out = append(out, seg)
	}
	return out
}

func joinOnboardingCoachSentences(sents []string) string {
	var b strings.Builder
	for _, s := range sents {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if b.Len() > 0 {
			if !strings.HasSuffix(strings.TrimSpace(b.String()), "\n") {
				b.WriteByte(' ')
			}
		}
		b.WriteString(s)
	}
	return strings.TrimSpace(b.String())
}

func filterOnboardingPraiseCoachingNotes(notes, locale string) string {
	notes = strings.TrimSpace(notes)
	if notes == "" {
		return averageOnboardingCoachPraiseFallback(locale)
	}
	paras := strings.Split(notes, "\n\n")
	var keptParas []string
	for _, p := range paras {
		sents := splitOnboardingCoachSentences(p)
		var kept []string
		for _, s := range sents {
			if !shouldDropOnboardingPraiseSentence(s) {
				kept = append(kept, s)
			}
		}
		if joined := joinOnboardingCoachSentences(kept); joined != "" {
			keptParas = append(keptParas, joined)
		}
	}
	if len(keptParas) == 0 {
		return averageOnboardingCoachPraiseFallback(locale)
	}
	return strings.Join(keptParas, "\n\n")
}

func applyOnboardingAveragePhotoCoachSafetyNet(out *dto.OnboardingSkinAnalyzeResponse, locale string) {
	if out == nil || !onboardingAveragePhotoNoIssues(out) {
		return
	}
	if strings.TrimSpace(out.CoachingNotes) != "" {
		out.CoachingNotes = filterOnboardingPraiseCoachingNotes(out.CoachingNotes, locale)
	}
	if textHasUnnegatedOnboardingPraise(out.Summary) {
		out.Summary = averageOnboardingNoIssuesSummary(locale)
	}
}

func applyAveragePhotoQualityCautiousCopy(out *dto.OnboardingSkinAnalyzeResponse, locale string) {
	if out == nil || !out.PhotoQuality.Sufficient {
		return
	}
	if normLower(out.PhotoQuality.ModelPhotoQuality) != "average" {
		return
	}
	if len(out.Issues) > 0 {
		return
	}
	applyOnboardingPraiseCautiousCopy(out, locale)
	applyOnboardingAveragePhotoCoachSafetyNet(out, locale)
}

func applyOnboardingLightMakeupCautiousCopy(out *dto.OnboardingSkinAnalyzeResponse, locale string) {
	if out == nil || !out.PhotoQuality.Sufficient || !onboardingResponseHasLightMakeupUnsure(out) {
		return
	}
	applyOnboardingPraiseCautiousCopy(out, locale)
	if strings.TrimSpace(out.CoachingNotes) != "" {
		out.CoachingNotes = filterOnboardingPraiseCoachingNotes(out.CoachingNotes, locale)
	}
}

func applyOnboardingPraiseCautiousCopy(out *dto.OnboardingSkinAnalyzeResponse, locale string) {
	if out == nil {
		return
	}
	if textHasUnnegatedOnboardingPraise(out.Summary) {
		out.Summary = averageOnboardingNoIssuesSummary(locale)
	} else if scrubbed := strings.TrimSpace(filterOnboardingPraiseProse(out.Summary)); scrubbed != "" && scrubbed != out.Summary {
		out.Summary = scrubbed
	}
	out.VisualObservations = filterOnboardingPraiseVisualLines(out.VisualObservations)
	if obs := strings.TrimSpace(out.DetailedObservations); obs != "" {
		out.DetailedObservations = strings.TrimSpace(filterOnboardingPraiseProse(obs))
	}
}
