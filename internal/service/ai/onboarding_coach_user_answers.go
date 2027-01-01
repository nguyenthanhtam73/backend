package ai

import (
	"strings"
	"unicode/utf8"
)

const (
	maxOnboardingAnswerFieldRunes = 64
	maxOnboardingAnalyzeConcerns  = 6
)

// OnboardingCoachUserAnswers are optional pre-photo onboarding picks (coach pass only; vision stays blind).
type OnboardingCoachUserAnswers struct {
	Goal         string
	Concerns     []string
	SkinTypeSelf string
}

// Any reports whether at least one validated answer should reach the coach.
func (a OnboardingCoachUserAnswers) Any() bool {
	return strings.TrimSpace(a.Goal) != "" ||
		len(a.Concerns) > 0 ||
		strings.TrimSpace(a.SkinTypeSelf) != ""
}

var allowedOnboardingGoals = map[string]struct{}{
	"glow": {}, "clear_acne": {}, "barrier": {}, "anti_aging": {}, "even_tone": {}, "unsure": {},
}

var allowedOnboardingSkinTypes = map[string]struct{}{
	"dry": {}, "oily": {}, "combo": {}, "combination": {}, "normal": {}, "sensitive": {}, "prefer_not": {},
}

var allowedOnboardingConcernIDs = map[string]struct{}{
	"acne": {}, "hyperpigmentation": {}, "dryness": {}, "redness": {}, "large_pores": {},
	"weak_barrier": {}, "dullness": {}, "dehydration": {}, "uneven_texture": {}, "oily": {},
}

// NormalizeOnboardingCoachUserAnswers trims, drops unknown enum values, caps concerns, and ignores long strings.
func NormalizeOnboardingCoachUserAnswers(goal, concernsCSV, skinTypeSelf string) OnboardingCoachUserAnswers {
	var out OnboardingCoachUserAnswers
	if g := normalizeOnboardingEnum(goal, allowedOnboardingGoals); g != "" {
		out.Goal = g
	}
	if st := normalizeOnboardingEnum(skinTypeSelf, allowedOnboardingSkinTypes); st != "" {
		if st == "combination" {
			st = "combo"
		}
		out.SkinTypeSelf = st
	}
	seen := map[string]struct{}{}
	for _, part := range strings.Split(concernsCSV, ",") {
		if len(out.Concerns) >= maxOnboardingAnalyzeConcerns {
			break
		}
		if c := normalizeOnboardingConcernID(part); c != "" {
			if _, dup := seen[c]; dup {
				continue
			}
			seen[c] = struct{}{}
			out.Concerns = append(out.Concerns, c)
		}
	}
	return out
}

func normalizeOnboardingConcernID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "oiliness" {
		s = "oily"
	}
	return normalizeOnboardingEnum(s, allowedOnboardingConcernIDs)
}

func normalizeOnboardingEnum(raw string, allowed map[string]struct{}) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || utf8.RuneCountInString(s) > maxOnboardingAnswerFieldRunes {
		return ""
	}
	if _, ok := allowed[s]; !ok {
		return ""
	}
	return s
}

func friendlyOnboardingGoal(raw, locale string) string {
	en := strings.EqualFold(strings.TrimSpace(locale), "en")
	switch normLower(raw) {
	case "glow":
		return ternaryLocale(locale, "healthy glow", "da sáng khoẻ")
	case "clear_acne":
		return ternaryLocale(locale, "clearer skin", "giảm mụn")
	case "barrier":
		return ternaryLocale(locale, "soothe easily irritated skin", "làm dịu / da dễ kích ứng")
	case "anti_aging":
		return ternaryLocale(locale, "plump / gentle anti-aging", "căng ẩm / chống lão hoá nhẹ")
	case "even_tone":
		return ternaryLocale(locale, "even skin tone", "đều màu da")
	case "unsure":
		if en {
			return "not sure yet"
		}
		return "chưa chắc"
	default:
		return strings.TrimSpace(raw)
	}
}

func appendOnboardingVisionUserConcernsBlock(b *strings.Builder, answers OnboardingCoachUserAnswers, locale string) {
	if len(answers.Concerns) == 0 {
		return
	}
	en := strings.EqualFold(strings.TrimSpace(locale), "en")
	b.WriteString("\n\nUSER_SELECTED_CONCERNS (before photos — if the photo clearly shows one, it MUST appear in issues[]; never invent issues not visible):\n")
	if en {
		b.WriteString("- Worried about: ")
	} else {
		b.WriteString("- Đang lo: ")
	}
	b.WriteString(joinFriendlyConcerns(answers.Concerns, locale))
	b.WriteByte('\n')
}

func appendOnboardingCoachUserAnswersBlock(b *strings.Builder, answers OnboardingCoachUserAnswers, locale string) {
	if !answers.Any() {
		return
	}
	en := strings.EqualFold(strings.TrimSpace(locale), "en")
	b.WriteString("\n\n")
	if en {
		b.WriteString("USER_ANSWERS (what the user picked before the photo):\n")
		if g := strings.TrimSpace(answers.Goal); g != "" {
			b.WriteString("- Goal: ")
			b.WriteString(friendlyOnboardingGoal(g, locale))
			b.WriteByte('\n')
		}
		if len(answers.Concerns) > 0 {
			b.WriteString("- Worried about: ")
			b.WriteString(joinFriendlyConcerns(answers.Concerns, locale))
			b.WriteByte('\n')
		}
		b.WriteString("- Self-described skin type: ")
		if st := strings.TrimSpace(answers.SkinTypeSelf); st != "" {
			b.WriteString(friendlySkinType(st, locale))
		} else {
			b.WriteString("not chosen")
		}
		b.WriteByte('\n')
		writeCoachPhotoVsUserSaidRules(b, locale, false)
		return
	}
	b.WriteString("USER_ANSWERS (người dùng tự chọn trước khi chụp):\n")
	if g := strings.TrimSpace(answers.Goal); g != "" {
		b.WriteString("- Mục tiêu: ")
		b.WriteString(friendlyOnboardingGoal(g, locale))
		b.WriteByte('\n')
	}
	if len(answers.Concerns) > 0 {
		b.WriteString("- Đang lo: ")
		b.WriteString(joinFriendlyConcerns(answers.Concerns, locale))
		b.WriteByte('\n')
	}
	b.WriteString("- Tự nhận loại da: ")
	if st := strings.TrimSpace(answers.SkinTypeSelf); st != "" {
		b.WriteString(friendlySkinType(st, locale))
	} else {
		b.WriteString("chưa chọn")
	}
	b.WriteByte('\n')
	writeCoachPhotoVsUserSaidRules(b, locale, false)
}

func joinFriendlyConcerns(ids []string, locale string) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		if s := strings.TrimSpace(friendlyConcern(id, locale)); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, ", ")
}

// FormatCoachPhotoVsUserSaidRulesBlock is appended next to SKIN_PROFILE_CONTEXT on check-in when profile fields exist.
func FormatCoachPhotoVsUserSaidRulesBlock(locale string) string {
	var b strings.Builder
	writeCoachPhotoVsUserSaidRules(&b, locale, true)
	if b.Len() == 0 {
		return ""
	}
	return "\n" + b.String()
}

func writeCoachPhotoVsUserSaidRules(b *strings.Builder, locale string, dailyCheckIn bool) {
	if strings.EqualFold(strings.TrimSpace(locale), "en") {
		b.WriteString(`Matching rules (photo vs what the user said — SKIN_PROFILE_CONTEXT):
`)
		if dailyCheckIn {
			b.WriteString(`- In daily check-ins: only bring up what the user said before when it relates to today's photo, at most 1 sentence. Do not open every time with «Just like you said».
`)
		}
		b.WriteString(`- When the photo matches what they said: open with «Just like you said, …» then add one specific sign you see in the photo.
- When the photo differs (e.g. they feel dry skin but the photo shows a shiny forehead): respond gently, NEVER deny or argue with the user. Example: «You feel your skin is dry, but in the photo your forehead looks a bit shiny — cheeks can be dry while the forehead is oilier. Try lightly touching your forehead around midday and notice how it feels.»
- Do not change the user's goal. If the photo suggests something else matters more, offer it as one optional sentence — do not replace their goal.
- Do not use: barrier fence metaphor, "conflict" pairing jargon, the English loanword for daily steps list, or Beta.
`)
		return
	}
	b.WriteString(`Quy tắc khớp:
`)
	if dailyCheckIn {
		b.WriteString(`- Ở check-in hằng ngày: chỉ nhắc lại điều người dùng từng nói khi nó liên quan tới ảnh hôm nay, tối đa 1 câu. Không mở đầu lần nào cũng bằng «Đúng như đã chọn».
`)
	}
	b.WriteString(`- Ảnh và câu trả lời giống nhau: nói «Đúng như đã chọn, …» rồi thêm 1 dấu hiệu cụ thể thấy trên ảnh.
- Ảnh khác câu trả lời (ví dụ tự nhận da khô, ảnh thấy trán bóng): nói nhẹ nhàng, KHÔNG phủ nhận hay cãi người dùng. Ví dụ: «Tự thấy da khô, còn trên ảnh vùng trán hơi bóng, có thể má khô còn trán dầu. Thử sờ nhẹ vùng trán vào giữa trưa xem nhé.»
- Không đổi mục tiêu của người dùng. Nếu ảnh gợi ý việc khác quan trọng hơn, nói thành 1 câu gợi ý, không thay mục tiêu.
- Không dùng các từ: hàng rào, kỵ nhau, routine, Beta.
`)
}
