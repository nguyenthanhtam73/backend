package ai

import (
	"encoding/json"
	"strings"

	"github.com/dadiary/backend/internal/dto"
)

// onboardingVisionUnreadableMeta is set when vision output cannot be parsed into skin JSON.
type onboardingVisionUnreadableMeta struct {
	Reason       string
	FinishReason string
}

func (m onboardingVisionUnreadableMeta) active() bool {
	return strings.TrimSpace(m.Reason) != ""
}

// PhotoLimitedReasonUnreadable marks vision responses that could not be parsed (refusal, filter, etc.).
const PhotoLimitedReasonUnreadable = "unreadable"

func onboardingUnreadablePhotoTips(locale string) []string {
	if strings.EqualFold(strings.TrimSpace(locale), "en") {
		return []string{
			"Retake one clear front-facing photo with your whole face visible.",
			"Remove masks, sunglasses, or hands blocking your face.",
			"Stand in even light and avoid strong backlight.",
		}
	}
	return []string{
		"Chụp lại 1 ảnh chính diện, thấy rõ cả khuôn mặt.",
		"Bỏ khẩu trang, kính râm hoặc tay che mặt.",
		"Đứng nơi đủ sáng, tránh ngược sáng.",
	}
}

func buildOnboardingUnreadableVisionResponse(locale string) *dto.OnboardingSkinAnalyzeResponse {
	out := &dto.OnboardingSkinAnalyzeResponse{
		Issues: []dto.OnboardingSkinIssue{},
	}
	out.PhotoQuality.Sufficient = false
	out.PhotoQuality.LimitedReason = PhotoLimitedReasonUnreadable
	out.PhotoQuality.Tips = onboardingUnreadablePhotoTips(locale)
	out.Confidence = 0.4
	return out
}

func onboardingVisionContentLooksLikeRefusal(content string) bool {
	low := strings.ToLower(strings.TrimSpace(content))
	if low == "" {
		return false
	}
	markers := []string{
		"i'm sorry", "i am sorry", "i cannot", "i can't", "can't help", "cannot help",
		"unable to assist", "not able to assist", "cannot assist", "can't assist",
		"against my", "violat", "policy",
	}
	for _, m := range markers {
		if strings.Contains(low, m) {
			return true
		}
	}
	return false
}

func classifyOnboardingVisionAPIResponse(finishReason, refusal, content string) (unreadable string) {
	if strings.EqualFold(strings.TrimSpace(finishReason), "content_filter") {
		return "content_filter"
	}
	if strings.TrimSpace(refusal) != "" {
		return "refusal"
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return "empty"
	}
	raw, err := ExtractJSONObject(content)
	if err != nil {
		return "parse"
	}
	if !json.Valid(raw) {
		if onboardingVisionContentLooksLikeRefusal(content) {
			return "refusal"
		}
		return "parse"
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return "parse"
	}
	if len(probe) == 0 {
		return "parse"
	}
	return ""
}
