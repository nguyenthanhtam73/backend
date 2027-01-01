package ai

import "strings"

type onboardingAutofillCopy struct {
	whyVI, whyEN string
	useVI        []string
	useEN        []string
	avoidVI      []string
	avoidEN      []string
}

func onboardingAutofillCopyTable() map[string]onboardingAutofillCopy {
	return map[string]onboardingAutofillCopy{
		"acne": {
			whyVI:   "Trên ảnh bạn có nốt mụn hoặc điểm viêm nhỏ nổi bật.",
			whyEN:   "The photo shows blemishes or small inflamed spots.",
			useVI:   []string{"Sữa rửa mặt gel dịu không bọt nhiều", "Gel chấm mụn chứa salicylic acid nồng độ thấp"},
			useEN:   []string{"Low-foam gentle gel cleanser", "Leave-on spot gel with low-strength salicylic acid"},
			avoidVI: []string{"Kem dưỡng đặc che nghẽn lỗ chân lông", "Xà phòng rửa mặt hoặc chà mạnh"},
			avoidEN: []string{"Heavy occlusive creams that clog pores", "Harsh bar soap or scrubbing"},
		},
		"oily": {
			whyVI:   "Da bạn đang bóng hoặc đổ dầu rõ ở vùng chữ T.",
			whyEN:   "Your skin looks shiny or oily in the T-zone.",
			useVI:   []string{"Sữa rửa mặt dạng gel dịu nhẹ", "Kem dưỡng dạng gel mỏng nhẹ"},
			useEN:   []string{"Mild gel cleanser", "Lightweight gel moisturizer"},
			avoidVI: []string{"Kem dưỡng đặc, nhiều dầu", "Rửa mặt quá nhiều lần trong ngày"},
			avoidEN: []string{"Rich heavy creams", "Washing the face too many times a day"},
		},
		"dark_spots": {
			whyVI:   "Ảnh cho thấy vùng da đậm màu hoặc thâm sau mụn.",
			whyEN:   "The photo shows darker patches or post-blemish marks.",
			useVI:   []string{"Serum vitamin C buổi sáng", "Kem chống nắng phổ rộng SPF 30+"},
			useEN:   []string{"Morning vitamin C serum", "Broad-spectrum SPF 30+ sunscreen"},
			avoidVI: []string{"Tẩy da chết grain to mỗi ngày", "Nặn mụn khi nốt còn đỏ"},
			avoidEN: []string{"Daily harsh scrubs", "Picking at spots while they are still red"},
		},
		"redness": {
			whyVI:   "Da bạn đang ửng đỏ hoặc dễ kích ứng trên ảnh.",
			whyEN:   "The photo shows redness or easily irritated skin.",
			useVI:   []string{"Sữa rửa mặt không hương liệu", "Kem dưỡng làm dịu có ceramide"},
			useEN:   []string{"Fragrance-free cleanser", "Soothing moisturizer with ceramides"},
			avoidVI: []string{"Toner có cồn", "Tẩy tế bào chết mạnh nhiều lần/tuần"},
			avoidEN: []string{"Alcohol-based toners", "Strong exfoliants several times a week"},
		},
		"large_pores": {
			whyVI:   "Lỗ chân lông trông to hoặc rõ trên ảnh.",
			whyEN:   "Pores look enlarged or visible in the photo.",
			useVI:   []string{"Sữa rửa mặt BHA nhẹ buổi tối", "Serum niacinamide nồng độ vừa"},
			useEN:   []string{"Gentle BHA cleanser at night", "Moderate-strength niacinamide serum"},
			avoidVI: []string{"Kem nền dày bít kín suốt ngày", "Xức nhân mụn bằng tay bẩn"},
			avoidEN: []string{"Heavy long-wear foundation all day", "Touching breakouts with unwashed hands"},
		},
		"dryness": {
			whyVI:   "Da trông khô, thiếu độ ẩm hoặc căng trên ảnh.",
			whyEN:   "Skin looks dry, tight, or low in moisture on the photo.",
			useVI:   []string{"Sữa rửa mặt sữa hoặc kem dịu", "Kem dưỡng đêm dạng kem đặc hơn"},
			useEN:   []string{"Creamy mild cleanser", "Richer night cream moisturizer"},
			avoidVI: []string{"Gel rửa mặt bọt mạnh buổi sáng", "Toner làm se khô da"},
			avoidEN: []string{"Foaming gel cleansers morning and night", "Drying astringent toners"},
		},
		"uneven_tone": {
			whyVI:   "Màu da trông không đều giữa các vùng trên ảnh.",
			whyEN:   "Skin tone looks uneven between areas in the photo.",
			useVI:   []string{"Serum làm sáng nhẹ (niacinamide hoặc vitamin C)", "Kem chống nắng hàng ngày"},
			useEN:   []string{"Gentle brightening serum (niacinamide or vitamin C)", "Daily sunscreen"},
			avoidVI: []string{"Kem trộn không rõ nguồn gốc", "Tẩy da chết vật lý mạnh"},
			avoidEN: []string{"Unlabeled lightening creams", "Aggressive physical scrubs"},
		},
		"fine_lines": {
			whyVI:   "Trên ảnh có nếp nhăn mảnh hoặc vùng da mỏng rõ hơn.",
			whyEN:   "Fine lines or thinner-looking areas show on the photo.",
			useVI:   []string{"Kem dưỡng có peptide hoặc retinol nhẹ", "Kem mắt dưỡng ẩm ban ngày"},
			useEN:   []string{"Moisturizer with peptides or mild retinol", "Hydrating daytime eye cream"},
			avoidVI: []string{"Phơi nắng không kem chống nắng", "Rửa mặt nước quá nóng"},
			avoidEN: []string{"Sun without sunscreen", "Very hot water when cleansing"},
		},
		"texture": {
			whyVI:   "Bề mặt da trông sần hoặc không mịn đều trên ảnh.",
			whyEN:   "Skin texture looks rough or uneven on the photo.",
			useVI:   []string{"Toner hoặc serum BHA nồng độ thấp", "Kem dưỡng phục hồi không hương liệu"},
			useEN:   []string{"Low-strength BHA toner or serum", "Fragrance-free barrier-support moisturizer"},
			avoidVI: []string{"Mặt nạ hạt scrub scrub 3–4 lần/tuần", "Chống nắng quên buổi sáng"},
			avoidEN: []string{"Grainy scrub masks more than twice a week", "Skipping morning sunscreen"},
		},
	}
}

func autofillCopyForIssue(id, locale string) (why string, use, avoid []string) {
	row, ok := onboardingAutofillCopyTable()[id]
	if !ok {
		return "", nil, nil
	}
	if stringsEqualFoldLocale(locale, "en") {
		return row.whyEN, append([]string(nil), row.useEN...), append([]string(nil), row.avoidEN...)
	}
	return row.whyVI, append([]string(nil), row.useVI...), append([]string(nil), row.avoidVI...)
}

func stringsEqualFoldLocale(locale, want string) bool {
	return strings.EqualFold(strings.TrimSpace(locale), want)
}
