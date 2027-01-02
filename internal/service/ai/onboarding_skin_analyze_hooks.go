package ai

import "encoding/json"

// OnboardingSkinAnalyzeHooks carries optional side channels for throwaway batch
// tooling. Production callers pass zero values; hooks are no-ops when unset.
type OnboardingSkinAnalyzeHooks struct {
	// VisionModelJSON receives the vision model JSON object bytes before mapOnboardingVisionRaw.
	VisionModelJSON func(json.RawMessage)
}

func onboardingCaptureVisionModelJSON(hooks OnboardingSkinAnalyzeHooks, raw []byte) {
	if hooks.VisionModelJSON == nil || len(raw) == 0 {
		return
	}
	hooks.VisionModelJSON(json.RawMessage(append([]byte(nil), raw...)))
}
