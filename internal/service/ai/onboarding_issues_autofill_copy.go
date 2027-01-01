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
			useVI:   []string{"Sữa rửa mặt dạng gel dịu nhẹ, ít bọt", "Gel chấm mụn có BHA nồng độ thấp (giảm sưng mụn)"},
			useEN:   []string{"Low-foam gentle gel cleanser", "Spot gel with low-strength BHA (helps calm bumps)"},
			avoidVI: []string{"Kem dưỡng đặc dễ gây bít lỗ chân lông", "Xà phòng rửa mặt hoặc chà mạnh"},
			avoidEN: []string{"Heavy creams that can clog pores", "Harsh bar soap or scrubbing"},
		},
		"oily": {
			whyVI:   "Da bạn hơi bóng dầu trên ảnh.",
			whyEN:   "Your skin looks a little shiny in the photo.",
			useVI:   []string{"Sữa rửa mặt dạng gel dịu nhẹ", "Kem dưỡng dạng gel mỏng nhẹ"},
			useEN:   []string{"Mild gel cleanser", "Lightweight gel moisturizer"},
			avoidVI: []string{"Kem dưỡng đặc, nhiều dầu", "Rửa mặt quá nhiều lần trong ngày"},
			avoidEN: []string{"Rich heavy creams", "Washing the face too many times a day"},
		},
		"dark_spots": {
			whyVI:   "Ảnh cho thấy vùng da đậm màu hoặc thâm sau mụn.",
			whyEN:   "The photo shows darker patches or post-blemish marks.",
			useVI:   []string{"Tinh chất vitamin C buổi sáng (giúp mờ thâm)", "Kem chống nắng phổ rộng, chỉ số 30 trở lên"},
			useEN:   []string{"Morning vitamin C serum (helps fade marks)", "Broad-spectrum SPF 30+ sunscreen"},
			avoidVI: []string{"Tẩy da chết hạt to mỗi ngày", "Nặn mụn khi nốt còn đỏ"},
			avoidEN: []string{"Daily harsh scrubs", "Picking at spots while they are still red"},
		},
		"redness": {
			whyVI:   "Da bạn đang ửng đỏ hoặc dễ kích ứng trên ảnh.",
			whyEN:   "The photo shows redness or easily irritated skin.",
			useVI:   []string{"Sữa rửa mặt không hương liệu", "Kem dưỡng làm dịu, hỗ trợ lớp bảo vệ da"},
			useEN:   []string{"Fragrance-free cleanser", "Soothing moisturizer (supports your skin barrier)"},
			avoidVI: []string{"Nước cân bằng có cồn", "Tẩy da chết mạnh nhiều lần mỗi tuần"},
			avoidEN: []string{"Alcohol-based toners", "Strong exfoliants several times a week"},
		},
		"large_pores": {
			whyVI:   "Lỗ chân lông trông to hoặc rõ trên ảnh.",
			whyEN:   "Pores look enlarged or visible in the photo.",
			useVI:   []string{"Sữa rửa mặt có BHA nhẹ buổi tối (làm sạch sâu lỗ chân lông)", "Tinh chất niacinamide (giúp lỗ chân lông trông gọn hơn)"},
			useEN:   []string{"Gentle BHA face wash at night (deep pore cleanse)", "Niacinamide serum (helps pores look tidier)"},
			avoidVI: []string{"Kem nền dày để cả ngày", "Sờ hoặc nặn mụn bằng tay chưa rửa"},
			avoidEN: []string{"Heavy foundation worn all day", "Touching or squeezing spots with unwashed hands"},
		},
		"dryness": {
			whyVI:   "Da trông khô, thiếu độ ẩm hoặc căng trên ảnh.",
			whyEN:   "Skin looks dry, tight, or low in moisture on the photo.",
			useVI:   []string{"Sữa rửa mặt sữa hoặc kem dịu", "Kem dưỡng đêm dạng kem đặc hơn"},
			useEN:   []string{"Creamy mild cleanser", "Richer night cream moisturizer"},
			avoidVI: []string{"Sữa rửa mặt tạo nhiều bọt, rửa cả sáng và tối", "Nước cân bằng làm se khô da"},
			avoidEN: []string{"Strong foaming cleansers morning and night", "Drying astringent toners"},
		},
		"uneven_tone": {
			whyVI:   "Màu da trông không đều giữa các vùng trên ảnh.",
			whyEN:   "Skin tone looks uneven between areas in the photo.",
			useVI:   []string{"Tinh chất niacinamide (giúp đều màu da)", "Kem chống nắng hàng ngày"},
			useEN:   []string{"Niacinamide serum (helps even tone)", "Daily sunscreen"},
			avoidVI: []string{"Kem trộn không rõ nguồn gốc", "Tẩy da chết vật lý mạnh"},
			avoidEN: []string{"Unlabeled lightening creams", "Aggressive physical scrubs"},
		},
		"fine_lines": {
			whyVI:   "Trên ảnh có vài nếp nhăn mảnh.",
			whyEN:   "A few fine lines show in the photo.",
			useVI:   []string{"Kem dưỡng có retinol nhẹ, dùng buổi tối (giúp mờ nếp nhăn)", "Kem mắt dưỡng ẩm ban ngày"},
			useEN:   []string{"Light retinol night cream (helps soften fine lines)", "Hydrating daytime eye cream"},
			avoidVI: []string{"Phơi nắng không kem chống nắng", "Rửa mặt nước quá nóng"},
			avoidEN: []string{"Sun without sunscreen", "Very hot water when cleansing"},
		},
		"texture": {
			whyVI:   "Bề mặt da trông sần hoặc không mịn đều trên ảnh.",
			whyEN:   "Skin texture looks rough or uneven on the photo.",
			useVI:   []string{"Nước cân bằng hoặc tinh chất BHA nhẹ (giúp da mịn hơn)", "Kem dưỡng phục hồi không hương liệu"},
			useEN:   []string{"Gentle BHA toner or serum (helps smoother texture)", "Fragrance-free soothing moisturizer"},
			avoidVI: []string{"Mặt nạ hạt chà xát hơn 2 lần mỗi tuần", "Quên kem chống nắng buổi sáng"},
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
		why, use, avoid = row.whyEN, append([]string(nil), row.useEN...), append([]string(nil), row.avoidEN...)
	} else {
		why, use, avoid = row.whyVI, append([]string(nil), row.useVI...), append([]string(nil), row.avoidVI...)
	}
	if id == "oily" {
		why = oilyAutofillWhy("mild", locale)
	}
	return why, use, avoid
}

func oilyAutofillWhy(level, locale string) string {
	if onboardingIssueLevelRank(level) >= onboardingIssueLevelRank("moderate") {
		if stringsEqualFoldLocale(locale, "en") {
			return "Your skin looks clearly shiny in the photo."
		}
		return "Da bạn trông bóng dầu rõ trên ảnh."
	}
	if stringsEqualFoldLocale(locale, "en") {
		return "Your skin looks a little shiny in the photo."
	}
	return "Da bạn hơi bóng dầu trên ảnh."
}

func stringsEqualFoldLocale(locale, want string) bool {
	return strings.EqualFold(strings.TrimSpace(locale), want)
}

// onboardingAutofillCopyIDs lists every issue id that must have full copy in the table tests.
var onboardingAutofillCopyIDs = onboardingAutoIssuePriorityOrder
