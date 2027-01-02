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
			useVI: []string{
				"Gel rửa mặt có BHA (giúp thông thoáng lỗ chân lông)",
				"Gel rửa mặt dịu nhẹ",
				"Gel chấm mụn có BHA nồng độ thấp (giảm sưng mụn)",
			},
			useEN: []string{
				"Gel cleanser with BHA (helps keep pores clear)",
				"Gentle low-foam gel cleanser",
				"Spot gel with low-strength BHA (helps calm bumps)",
			},
			avoidVI: []string{"Chạm tay lên mặt", "Chà xát mạnh khi rửa mặt", "Nặn mụn khi nốt còn đỏ"},
			avoidEN: []string{"Touching your face often", "Scrubbing harshly when cleansing", "Squeezing spots while they are red"},
		},
		"oily": {
			whyVI:   "Da bạn hơi bóng dầu trên ảnh.",
			whyEN:   "Your skin looks a little shiny in the photo.",
			useVI:   []string{"Gel rửa mặt dịu nhẹ", "Kem dưỡng dạng gel không dầu", "Kem chống nắng mỏng, không bí da"},
			useEN:   []string{"Gentle gel cleanser", "Oil-free gel moisturizer", "Light daily sunscreen"},
			avoidVI: []string{"Sản phẩm có cồn mạnh", "Kem dưỡng đặc, nhiều dầu", "Rửa mặt quá nhiều lần trong ngày"},
			avoidEN: []string{"Strong alcohol toners", "Rich heavy creams", "Washing the face too many times a day"},
		},
		"dark_spots": {
			whyVI:   "Ảnh cho thấy vùng da đậm màu hoặc thâm sau mụn.",
			whyEN:   "The photo shows darker patches or post-blemish marks.",
			useVI: []string{
				"Kem chống nắng mỗi sáng (giúp thâm không đậm thêm)",
				"Tinh chất vitamin C buổi sáng (giúp mờ thâm)",
				"Tinh chất niacinamide (giúp đều màu da)",
			},
			useEN: []string{
				"Morning sunscreen (helps marks from getting darker)",
				"Morning vitamin C serum (helps fade marks)",
				"Niacinamide serum (helps even tone)",
			},
			avoidVI: []string{"Tẩy da chết hạt to mỗi ngày", "Nặn mụn khi nốt còn đỏ", "Phơi nắng không chống nắng"},
			avoidEN: []string{"Daily harsh scrubs", "Picking at spots while they are still red", "Sun exposure without sunscreen"},
		},
		"redness": {
			whyVI:   "Da bạn đang ửng đỏ hoặc dễ kích ứng trên ảnh.",
			whyEN:   "The photo shows redness or easily irritated skin.",
			useVI:   []string{"Sữa rửa mặt không hương liệu", "Kem dưỡng có ceramide", "Kem chống nắng dịu, không cồn"},
			useEN:   []string{"Fragrance-free cleanser", "Moisturizer with ceramides", "Gentle alcohol-free sunscreen"},
			avoidVI: []string{"Sản phẩm có hương liệu", "Sản phẩm có cồn", "Tẩy da chết mạnh nhiều lần mỗi tuần"},
			avoidEN: []string{"Fragranced products", "Products with alcohol", "Strong exfoliants several times a week"},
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
			useVI:   []string{"Sữa rửa mặt sữa hoặc kem dịu", "Kem dưỡng có ceramide", "Kem dưỡng đêm dạng kem đặc hơn"},
			useEN:   []string{"Creamy mild cleanser", "Moisturizer with ceramides", "Richer night cream moisturizer"},
			avoidVI: []string{"Sữa rửa mặt tạo nhiều bọt", "Nước cân bằng có cồn", "Rửa mặt nước quá nóng"},
			avoidEN: []string{"Strong foaming cleansers", "Alcohol-based toners", "Very hot cleansing water"},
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
