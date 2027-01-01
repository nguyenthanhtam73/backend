package ai

// Shared copy: photo-specific detail limits (no fixed minimum counts).
const (
	coachPhotoDetailRuleVI = "Chỉ nói những gì nhìn thấy trong ảnh, tối đa 4 ý (vùng + dấu hiệu + mức độ). Ảnh chỉ có 1–2 dấu hiệu thì nói 1–2, nếu ảnh đủ rõ thì nói vùng còn lại trông ổn; ảnh chưa rõ thì không khẳng định. Mỗi ý phải có trong VISION_SUMMARY_JSON, không thêm chi tiết mới."
	coachPhotoDetailRuleEN = "Only state what is visible in the photo, at most 4 points (region + cue + degree). If the photo shows only 1–2 signs, say 1–2; if the photo is clear enough, note the other regions look fine; if the photo is not clear, do not claim that. Each point must come from VISION_SUMMARY_JSON — do not invent new details."

	onboardingPhotoDetailRuleVI = "Chỉ nói những gì nhìn thấy trong ảnh, tối đa 4 ý; mỗi ý 1 dấu hiệu thật. Ít dấu hiệu thì ít ý hơn, không viết cho đủ số."
)