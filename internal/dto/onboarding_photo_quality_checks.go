package dto

// OnboardingPhotoQualityChecks holds parsed onboarding vision photo_assessment values (debug).
type OnboardingPhotoQualityChecks struct {
	FaceCount       *int   `json:"face_count,omitempty"`
	FaceFrontalFull string `json:"face_frontal_full,omitempty"`
	FaceInFrame     string `json:"face_in_frame,omitempty"`
	Occlusion       string `json:"occlusion,omitempty"`
	OcclusionCause  string `json:"occlusion_cause,omitempty"`
	Lighting        string `json:"lighting,omitempty"`
	Sharpness       string `json:"sharpness,omitempty"`
	Compression     string `json:"compression,omitempty"`
	Filter          string `json:"filter,omitempty"`
	MakeupFilter    string `json:"makeup_filter,omitempty"`
}
