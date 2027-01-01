package ai

import (
	"encoding/json"
	"strconv"
	"strings"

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
	occlusion       string
	lighting        string
	sharpness       string
	compression     string
	filter          string
	makeupFilter    string
}

func (p onboardingPhotoAssessmentParsed) toDTO() *dto.OnboardingPhotoQualityChecks {
	if p.faceCount == nil && p.faceFrontalFull == "" && p.occlusion == "" && p.lighting == "" &&
		p.sharpness == "" && p.compression == "" && p.filter == "" {
		return nil
	}
	out := &dto.OnboardingPhotoQualityChecks{
		FaceFrontalFull: p.faceFrontalFull,
		Occlusion:       p.occlusion,
		Lighting:        p.lighting,
		Sharpness:       p.sharpness,
		Compression:     p.compression,
		Filter:          p.filter,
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
		Occlusion       json.RawMessage `json:"occlusion"`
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
	out.occlusion = parsePhotoAssessmentEnum(fields.Occlusion)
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
	var n int
	if err := json.Unmarshal(raw, &n); err == nil {
		return &n
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err == nil {
		i := int(f)
		return &i
	}
	s := strings.TrimSpace(string(raw))
	if s == "" {
		return nil
	}
	if i, err := strconv.Atoi(s); err == nil {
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
			tip:    func() string { return onboardingPhotoGateTip(locale, "occlusion") },
		},
		{
			reason: PhotoLimitedReasonFraming,
			ok: func() bool {
				switch parsed.faceFrontalFull {
				case "no":
					return true
				case "partial":
					return true
				default:
					return false
				}
			},
			tip: func() string { return onboardingPhotoGateTip(locale, "framing") },
		},
		{
			reason: PhotoLimitedReasonMakeupFilter,
			ok: func() bool {
				return parsed.filter == "heavy" || parsed.makeupFilter == MakeupFilterClear
			},
			tip: func() string {
				if line := ClarifyRetakeLine(PhotoLimitedReasonMakeupFilter, locale); line != "" {
					return line
				}
				return onboardingPhotoGateTip(locale, "filter_heavy")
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

func onboardingPhotoGateTip(locale, key string) string {
	en := strings.EqualFold(strings.TrimSpace(locale), "en")
	switch key {
	case "face_count_zero":
		if en {
			return "Fit your whole face in the frame."
		}
		return "Đưa cả khuôn mặt vào khung."
	case "face_count_multi":
		if en {
			return "Use one person with a clear face in the photo."
		}
		return "Chỉ chụp 1 người, thấy rõ khuôn mặt."
	case "occlusion":
		if en {
			return "Remove masks, glasses, or hair covering your face."
		}
		return "Bỏ khẩu trang, kính hoặc tóc che mặt."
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
		return "On this photo Bé Da does not see a stand-out concern, but the image is not very clear so something could be missed."
	}
	return "Trên ảnh này Bé Da chưa thấy vấn đề nổi bật, nhưng ảnh chưa thật rõ nên có thể bỏ sót."
}

var onboardingVisualPraiseSubstrings = []string{
	"mịn màng", "rất mịn", "khá mịn", "hoàn hảo", "không tì vết", "rất khỏe",
	"very smooth", "flawless", "perfect skin", "very healthy",
}

func filterOnboardingPraiseVisualLines(lines []string) []string {
	if len(lines) == 0 {
		return lines
	}
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		low := strings.ToLower(line)
		praise := false
		for _, sub := range onboardingVisualPraiseSubstrings {
			if strings.Contains(low, sub) {
				praise = true
				break
			}
		}
		if !praise {
			out = append(out, line)
		}
	}
	return out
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
	out.Summary = averageOnboardingNoIssuesSummary(locale)
	out.VisualObservations = filterOnboardingPraiseVisualLines(out.VisualObservations)
}
