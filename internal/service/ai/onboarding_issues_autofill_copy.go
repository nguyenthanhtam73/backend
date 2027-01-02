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
			whyVI: "Trên ảnh bạn có nốt mụn hoặc điểm viêm nhỏ nổi bật.",
			whyEN: "The photo shows blemishes or small inflamed spots.",
			useVI: []string{
				"Gel rửa mặt có BHA (giúp thông thoáng lỗ chân lông)",
				"Gel chấm mụn có BHA nồng độ thấp (giảm sưng mụn)",
				"Gel azelaic acid nhẹ (giảm mụn và đỏ)",
				"Gel rửa mặt dịu nhẹ",
				"Kem dưỡng không dầu, không gây bít tắc",
				"Sữa rửa mặt dịu nhẹ không hương liệu",
			},
			useEN: []string{
				"BHA gel cleanser (helps clear pores)",
				"Spot gel with low-strength BHA (helps calm bumps)",
				"Gentle azelaic acid gel (calms spots and redness)",
				"Oil-free non-comedogenic moisturizer",
				"Gentle low-foam gel cleanser",
				"Fragrance-free gentle cleanser",
			},
			avoidVI: []string{"Chạm tay lên mặt", "Chà xát mạnh khi rửa mặt", "Nặn mụn khi nốt còn đỏ", "Đắp mặt nạ nhiều ngày liên tiếp"},
			avoidEN: []string{"Touching your face often", "Scrubbing harshly when cleansing", "Squeezing spots while they are red", "Sheet masks every day back-to-back"},
		},
		"oily": {
			whyVI:   "Da bạn hơi bóng dầu trên ảnh.",
			whyEN:   "Your skin looks a little shiny in the photo.",
			useVI:   []string{"Gel rửa mặt dịu nhẹ", "Kem dưỡng dạng gel không dầu", "Kem chống nắng mỏng, không bí da", "Tinh chất niacinamide buổi tối"},
			useEN:   []string{"Gentle gel cleanser", "Oil-free gel moisturizer", "Light daily sunscreen", "Niacinamide serum at night"},
			avoidVI: []string{"Sản phẩm có cồn mạnh", "Chứa cồn", "Kem dưỡng đặc, nhiều dầu", "Rửa mặt quá nhiều lần trong ngày", "Kem nền dầu để cả ngày"},
			avoidEN: []string{"Strong alcohol toners", "Products with alcohol", "Rich heavy creams", "Washing the face too many times a day", "Oily foundation all day"},
		},
		"dark_spots": {
			whyVI: "Ảnh cho thấy vùng da đậm màu hoặc thâm sau mụn.",
			whyEN: "The photo shows darker patches or post-blemish marks.",
			useVI: []string{
				"Kem chống nắng mỗi sáng (giúp thâm không đậm thêm)",
				"Tinh chất vitamin C buổi sáng (giúp mờ thâm)",
				"Tinh chất niacinamide (giúp đều màu da)",
				"Tinh chất azelaic acid nhẹ buổi tối (hỗ trợ mờ thâm)",
			},
			useEN: []string{
				"Morning sunscreen (helps marks from getting darker)",
				"Morning vitamin C serum (helps fade marks)",
				"Niacinamide serum (helps even tone)",
				"Light azelaic acid serum at night (helps fade marks)",
			},
			avoidVI: []string{"Tẩy da chết hạt to mỗi ngày", "Nặn mụn khi nốt còn đỏ", "Phơi nắng không chống nắng", "Kem trộn không rõ nguồn gốc", "Chà xát mạnh khi rửa mặt"},
			avoidEN: []string{"Daily harsh scrubs", "Picking at spots while they are still red", "Sun exposure without sunscreen", "Unlabeled lightening creams", "Scrubbing harshly when cleansing"},
		},
		"redness": {
			whyVI:   "Da bạn đang ửng đỏ hoặc dễ kích ứng trên ảnh.",
			whyEN:   "The photo shows redness or easily irritated skin.",
			useVI:   []string{"Sữa rửa mặt không hương liệu", "Kem dưỡng có ceramide", "Kem chống nắng dịu, không cồn", "Tinh chất cấp ẩm dịu không mùi"},
			useEN:   []string{"Fragrance-free cleanser", "Moisturizer with ceramides", "Gentle alcohol-free sunscreen", "Fragrance-free hydrating essence"},
			avoidVI: []string{"Sản phẩm có hương liệu", "Có cồn", "Tẩy da chết mạnh nhiều lần mỗi tuần", "Chà xát mạnh khi rửa mặt", "Mặt nạ tẩy tế bào chết mỗi ngày"},
			avoidEN: []string{"Fragranced products", "Alcohol toners", "Strong exfoliants several times a week", "Scrubbing harshly when cleansing", "Daily exfoliating masks"},
		},
		"large_pores": {
			whyVI:   "Lỗ chân lông trông to hoặc rõ trên ảnh.",
			whyEN:   "Pores look enlarged or visible in the photo.",
			useVI:   []string{"Sữa rửa mặt có BHA nhẹ buổi tối (làm sạch sâu lỗ chân lông)", "Tinh chất niacinamide (giúp lỗ chân lông trông gọn hơn)", "Gel rửa mặt dịu nhẹ", "Kem chống nắng mỏng buổi sáng"},
			useEN:   []string{"Gentle BHA face wash at night (deep pore cleanse)", "Niacinamide serum (helps pores look tidier)", "Gentle gel cleanser", "Light morning sunscreen"},
			avoidVI: []string{"Kem nền dày để cả ngày", "Sờ hoặc nặn mụn bằng tay chưa rửa", "Kem dưỡng đặc bít lỗ chân lông", "Chạm tay lên mặt"},
			avoidEN: []string{"Heavy foundation worn all day", "Touching or squeezing spots with unwashed hands", "Heavy pore-clogging creams", "Touching your face often"},
		},
		"dryness": {
			whyVI:   "Da trông khô, thiếu độ ẩm hoặc căng trên ảnh.",
			whyEN:   "Skin looks dry, tight, or low in moisture on the photo.",
			useVI:   []string{"Sữa rửa mặt sữa hoặc kem dịu", "Kem dưỡng có ceramide", "Kem dưỡng đêm dạng kem đặc hơn", "Tinh chất cấp ẩm không mùi"},
			useEN:   []string{"Creamy mild cleanser", "Moisturizer with ceramides", "Richer night cream moisturizer", "Fragrance-free hydrating essence"},
			avoidVI: []string{"Sữa rửa mặt tạo nhiều bọt", "Nước cân bằng có cồn", "Rửa mặt nước quá nóng", "Tẩy da chết mạnh nhiều lần mỗi tuần", "Phơi gió lạnh không dưỡng ẩm"},
			avoidEN: []string{"Strong foaming cleansers", "Alcohol-based toners", "Very hot cleansing water", "Strong exfoliants several times a week", "Cold wind without moisturizer"},
		},
		"uneven_tone": {
			whyVI: "Màu da trông không đều giữa các vùng trên ảnh.",
			whyEN: "Skin tone looks uneven between areas in the photo.",
			useVI: []string{
				"Tinh chất azelaic acid nhẹ (giúp đều màu da)",
				"Tinh chất tranexamic nhẹ buổi tối",
				"Tinh chất cấp ẩm vitamin C nhẹ buổi sáng",
				"Mặt nạ dưỡng sáng dịu 1–2 lần mỗi tuần",
			},
			useEN: []string{
				"Azelaic acid serum (helps even tone)",
				"Tranexamic acid serum at night",
				"Light hydrating vitamin C serum in the morning",
				"Gentle brightening mask once or twice a week",
			},
			avoidVI: []string{"Kem trộn không rõ nguồn gốc", "Tẩy da chết vật lý mạnh", "Phơi nắng không che chắn", "Chà xát mạnh khi rửa mặt", "Đổi sản phẩm mạnh liên tục"},
			avoidEN: []string{"Unlabeled lightening creams", "Aggressive physical scrubs", "Unprotected sun exposure", "Scrubbing harshly when cleansing", "Switching harsh products too often"},
		},
		"fine_lines": {
			whyVI: "Trên ảnh có vài nếp nhăn mảnh.",
			whyEN: "A few fine lines show in the photo.",
			useVI: []string{
				"Kem retinol nhẹ buổi tối (2–3 tối mỗi tuần, không dùng khi mang thai)",
				"Kem mắt dưỡng ẩm ban ngày",
				"Kem chống nắng chống lão hóa buổi sáng",
				"Tinh chất phục hồi da nhẹ buổi tối",
			},
			useEN: []string{
				"Gentle night retinol cream (2–3 nights/week, not in pregnancy)",
				"Hydrating daytime eye cream",
				"Anti-aging morning sunscreen",
				"Light peptide serum at night",
			},
			avoidVI: []string{"Phơi nắng không kem chống nắng", "Rửa mặt nước quá nóng", "Hút thuốc lá", "Ngủ ít nhiều ngày liên tiếp", "Massage mạnh quanh mắt"},
			avoidEN: []string{"Sun without sunscreen", "Very hot water when cleansing", "Smoking", "Several nights of poor sleep", "Rubbing hard around the eyes"},
		},
		"texture": {
			whyVI: "Bề mặt da trông sần hoặc không mịn đều trên ảnh.",
			whyEN: "Skin texture looks rough or uneven on the photo.",
			useVI: []string{
				"Nước cân bằng hoặc tinh chất BHA nhẹ (giúp da mịn hơn)",
				"Kem dưỡng phục hồi không hương liệu",
				"Sữa rửa mặt dịu nhẹ",
				"Kem chống nắng mỏng buổi sáng",
			},
			useEN: []string{
				"Gentle BHA toner or serum (helps smoother texture)",
				"Fragrance-free soothing moisturizer",
				"Gentle creamy cleanser",
				"Light morning sunscreen",
			},
			avoidVI: []string{"Mặt nạ hạt chà xát hơn 2 lần mỗi tuần", "Quên kem chống nắng buổi sáng", "Nặn mụn ẩn bằng tay", "Chà xát mạnh khi rửa mặt", "Sản phẩm có cồn mạnh"},
			avoidEN: []string{"Grainy scrub masks more than twice a week", "Skipping morning sunscreen", "Squeezing clogged bumps by hand", "Scrubbing harshly when cleansing", "Strong alcohol products"},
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
