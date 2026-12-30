package ai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/dto"
)

func TestRewritePhotoEdgeCheekCue_Table(t *testing.T) {
	t.Parallel()
	swapCtx := func() json.RawMessage {
		f := false
		return mustRawJSON(t, dto.StoredPhotoContext{Images: []dto.PhotoMetaImage{{Index: 0, Mirrored: &f}}})
	}
	noSwapCtx := func() json.RawMessage {
		tm := true
		return mustRawJSON(t, dto.StoredPhotoContext{Images: []dto.PhotoMetaImage{{Index: 0, Mirrored: &tm}}})
	}

	type row struct {
		name  string
		in    string
		ctx   json.RawMessage
		known bool
		en    bool
		want  string
	}
	rows := []row{
		{
			name: "known left_cheek note unchanged", in: "Má trái hơi đỏ.", ctx: swapCtx(), known: true,
			want: "Má trái hơi đỏ.",
		},
		{
			name: "known photo-edge with swap", in: "Da mát, má bên trái ảnh hơi đỏ", ctx: swapCtx(), known: true,
			want: "Da mát, má phải hơi đỏ",
		},
		{
			name: "known photo-edge without swap", in: "Da mát, má bên trái ảnh hơi đỏ", ctx: noSwapCtx(), known: true,
			want: "Da mát, má trái hơi đỏ",
		},
		{
			name: "known bare má unchanged", in: "má hơi khô", ctx: swapCtx(), known: true,
			want: "má hơi khô",
		},
		{
			name: "known máy unchanged", in: "Cần máy rửa mặt nhẹ", ctx: swapCtx(), known: true,
			want: "Cần máy rửa mặt nhẹ",
		},
		{
			name: "known mát unchanged", in: "Da mát.", ctx: swapCtx(), known: true,
			want: "Da mát.",
		},
		{
			name: "known máu unchanged", in: "Không thấy máu.", ctx: swapCtx(), known: true,
			want: "Không thấy máu.",
		},
		{
			name: "unknown máy unchanged", in: "Cần máy rửa mặt nhẹ", known: false,
			want: "Cần máy rửa mặt nhẹ",
		},
		{
			name: "unknown dual clause", in: "Má trái hơi đỏ, vùng má phải ổn", known: false,
			want: "Một bên má hơi đỏ, bên còn lại ổn",
		},
		{
			name: "unknown compare comma", in: "So với má phải, má trái đỏ hơn.", known: false,
			want: "So với một bên má, bên còn lại đỏ hơn.",
		},
		{
			name: "unknown nốt comma", in: "Nốt ở má trái, má phải có vết thâm.", known: false,
			want: "Nốt ở một bên má, bên còn lại có vết thâm.",
		},
		{
			name: "unknown third mention", in: "Má trái đỏ hơn má phải, má trái cũng sần.", known: false,
			want: "Một bên má đỏ hơn bên còn lại, một bên má cũng sần.",
		},
		{
			name: "unknown both adjacent whitespace", in: "Má trái má phải đều khô", known: false,
			want: "Hai bên má đều khô",
		},
		{
			name: "unknown both adjacent và no marker", in: "má trái và má phải hơi khô", known: false,
			want: "Một bên má và bên còn lại hơi khô",
		},
		{
			name: "unknown single cheek sentence", in: "Má phải có vài nốt. Trán ổn.", known: false,
			want: "Vùng má có vài nốt. Trán ổn.",
		},
		{
			name: "unknown mát unchanged", in: "Da mát, má trái đỏ", known: false,
			want: "Da mát, vùng má đỏ",
		},
		{
			name: "unknown two sentences both sides", in: "Má trái hơi đỏ. Má phải ổn.", known: false,
			want: "Một bên má hơi đỏ. Bên còn lại ổn.",
		},
		{
			name: "unknown reading order right first", in: "Má phải đỏ hơn má trái.", known: false,
			want: "Một bên má đỏ hơn bên còn lại.",
		},
		{
			name: "unknown cả lẫn both", in: "Cả má trái lẫn má phải đều hơi khô.", known: false,
			want: "Cả hai bên má đều hơi khô.",
		},
		{
			name: "unknown cả hai má và đều", in: "Cả hai má trái và má phải đều khô.", known: false,
			want: "Cả hai bên má đều khô.",
		},
		{
			name: "unknown má trái và phải đều", in: "Má trái và phải đều khô.", known: false,
			want: "Hai bên má đều khô.",
		},
		{
			name: "VI slash both", in: "Má trái/phải đều khô.", known: false,
			want: "Hai bên má đều khô.",
		},
		{
			name: "VI và phải no đều", in: "Má trái và phải hơi khô.", known: false,
			want: "Hai bên má hơi khô.",
		},
		{
			name: "VI phải và trái", in: "Má phải và trái đỏ nhẹ.", known: false,
			want: "Hai bên má đỏ nhẹ.",
		},
		{
			name: "VI phải must unchanged", in: "Bạn phải bôi kem chống nắng.", known: false,
			want: "Bạn phải bôi kem chống nắng.",
		},
		{
			name: "VI trái cây unchanged", in: "Uống nước ép trái cây.", known: false,
			want: "Uống nước ép trái cây.",
		},
		{
			name: "mixed VI note EN cheek unknown locale vi", in: "Má trái hơi đỏ; small spot on the left cheek.", known: false, en: false,
			want: "Vùng má hơi đỏ; small spot on the cheek area.",
		},
		{
			name: "unknown bên má trái single", in: "Bên má trái đỏ.", known: false,
			want: "Vùng má đỏ.",
		},
		{
			name: "unknown ở bên má trái", in: "Đỏ ở bên má trái.", known: false,
			want: "Đỏ ở vùng má.",
		},
		{
			name: "unknown single side in clause", in: "Hôm nay da ổn, chỉ má trái có vài nốt.", known: false,
			want: "Hôm nay da ổn, chỉ vùng má có vài nốt.",
		},
		{
			name: "unknown same side twice", in: "Má trái hơi đỏ. Má trái cũng khô.", known: false,
			want: "Vùng má hơi đỏ. Vùng má cũng khô.",
		},
		{
			name: "VI hai má trái phải", in: "Hai má trái phải đều ổn.", known: false,
			want: "Hai bên má đều ổn.",
		},
		{
			name: "EN known bare photo side unchanged", in: "Redness on the left side of the photo.", ctx: swapCtx(), known: true, en: true,
			want: "Redness on the left side of the photo.",
		},
		{
			name: "VI unknown bare photo side unchanged", in: "Ảnh hơi tối ở bên trái ảnh.", known: false,
			want: "Ảnh hơi tối ở bên trái ảnh.",
		},
		{
			name: "VI known bare photo side unchanged", in: "Bên phải ảnh bị lóa sáng.", ctx: swapCtx(), known: true,
			want: "Bên phải ảnh bị lóa sáng.",
		},
		{
			name: "VI hyphen both cheeks", in: "Má trái-phải đều khô.", known: false,
			want: "Hai bên má đều khô.",
		},
		{
			name: "VI en dash both cheeks", in: "Má phải–trái hơi khô.", known: false,
			want: "Hai bên má hơi khô.",
		},
		{
			name: "EN left-hand cheek single", in: "The left-hand cheek is red.", known: false, en: true,
			want: "Cheek area is red.",
		},
		{
			name: "VI má trái ảnh unknown", in: "Má trái ảnh hơi đỏ.", known: false,
			want: "Vùng má hơi đỏ.",
		},
		{
			name: "VI má trái ảnh known swap", in: "Má trái ảnh hơi đỏ.", ctx: swapCtx(), known: true,
			want: "Má phải hơi đỏ.",
		},
		{
			name: "EN unknown single cheek", in: "Small spot on the left cheek.", known: false, en: true,
			want: "Small spot on the cheek area.",
		},
		{
			name: "EN unknown sentence start", in: "Left cheek looks dry.", known: false, en: true,
			want: "Cheek area looks dry.",
		},
		{
			name: "EN unknown dual clause articles", in: "The left cheek is red and the right cheek is fine.", known: false, en: true,
			want: "One cheek is red and the other is fine.",
		},
		{
			name: "EN both the cheeks", in: "Both the left cheek and the right cheek look dry.", known: false, en: true,
			want: "Both cheeks look dry.",
		},
		{
			name: "EN the left and the right cheek", in: "the left and the right cheek look dry", known: false, en: true,
			want: "Both cheeks look dry",
		},
		{
			name: "EN both cheeks joined phrase", in: "Both left cheek and right cheek look dry.", known: false, en: true,
			want: "Both cheeks look dry.",
		},
		{
			name: "EN the left and right cheeks", in: "The left and right cheeks look dry.", known: false, en: true,
			want: "Both cheeks look dry.",
		},
		{
			name: "EN cheek on photo edge unknown", in: "Cheek on the left side of the image looks red.", known: false, en: true,
			want: "Cheek area looks red.",
		},
		{
			name: "EN possessive determiners", in: "Your right cheek looks calmer than your left cheek.", known: false, en: true,
			want: "One cheek looks calmer than the other.",
		},
		{
			name: "VI hai má plus single side", in: "Hai má đều ổn, má trái hơi khô.", known: false,
			want: "Hai má đều ổn, một bên má hơi khô.",
		},
		{
			name: "pH unchanged unknown", in: "pH da hơi thấp.", known: false,
			want: "pH da hơi thấp.",
		},
		{
			name: "iPhone then cheek rewrite", in: "Dùng iPhone chụp. Má trái hơi đỏ.", known: false,
			want: "Dùng iPhone chụp. Vùng má hơi đỏ.",
		},
		{
			name: "Vd abbrev no mid cap", in: "Vd. má trái đỏ", known: false,
			want: "Vd. vùng má đỏ",
		},
		{
			name: "bare trái phải unchanged", in: "Chia đôi trái/phải.", known: false,
			want: "Chia đôi trái/phải.",
		},
		{
			name: "vùng má drop photo edge", in: "Vùng má bên trái ảnh đỏ.", known: false,
			want: "Vùng má đỏ.",
		},
		{
			name: "EN cheeks paren side", in: "Cheeks (left/right) look dry.", known: false, en: true,
			want: "Cheeks look dry.",
		},
		{
			name: "EN e.g. no cap after inner dot", in: "Skin looks fine, e.g. left cheek is smooth.", known: false, en: true,
			want: "Skin looks fine, e.g. cheek area is smooth.",
		},
		{
			name: "EN use e.g. cheek", in: "Use e.g. left cheek.", known: false, en: true,
			want: "Use e.g. cheek area.",
		},
		{
			name: "v.v. no cap after inner dot", in: "Da khô v.v. má trái hơi đỏ.", known: false,
			want: "Da khô v.v. vùng má hơi đỏ.",
		},
		{
			name: "photo edge pair becomes hai bên má", in: "Vùng má bên trái ảnh và vùng má bên phải ảnh đều khô.", known: false,
			want: "Hai bên má đều khô.",
		},
	}
	for _, tc := range rows {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := polishCheekUserCopy(tc.in, tc.ctx, tc.known, tc.en)
			if got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestPolishUnknownCheekZoneNotes_Paired(t *testing.T) {
	t.Parallel()
	items := []map[string]any{
		{"zone": "left_cheek", "note": "Má trái hơi đỏ."},
		{"zone": "right_cheek", "note": "Má phải trông ổn."},
	}
	polishUnknownCheekZoneNotes(items, false)
	gotL, _ := items[0]["note"].(string)
	gotR, _ := items[1]["note"].(string)
	if gotL != "Một bên má hơi đỏ." {
		t.Fatalf("left %q", gotL)
	}
	if gotR != "Bên còn lại trông ổn." {
		t.Fatalf("right %q", gotR)
	}
}

func TestApplyCheekSideCopyAtSave_AllFields(t *testing.T) {
	t.Parallel()
	labels := map[string]any{
		"cheek_side_known":     false,
		"situation_analysis":   "Má trái đỏ, left cheek too.",
		"concern_alignment":    "Khớp má phải / right cheek.",
		"photo_limited_note":   "Má trái mờ, trái/phải khó so.",
		"summary_notes":        "Má phải ổn; the left cheek is fine.",
		"strengths":            []string{"Má trái sạch, right cheek calm."},
		"routine_hints":        []string{"Sáng: chăm má phải và left cheek."},
		"avoid_or_patch":       []string{"Đừng chạm má trái, left side of the image unclear."},
		"clarify_questions":    []string{"Má phải có đau không? Any right cheek pain?"},
		"care_suggestions":     []CoachCareSuggestion{{Step: "Dưỡng má trái", Why: "Má phải khô, left cheek dry"}},
		"improvements":         []dto.CoachImprovementItem{{Tip: "Chăm má trái", Why: "Má phải đỏ, right cheek red"}},
		"product_guidance":     []dto.ProductGuidanceItem{{Why: "Má trái khô, left cheek needs moisture"}},
		"visible_observations": []string{"Má phải hơi đỏ, right cheek slight flush"},
		"zone_notes":           []dto.CoachZoneNote{{Zone: "left_cheek", Note: "Má trái nhẹ."}, {Zone: "right_cheek", Note: "Má phải ổn."}},
		"skin_score_notes":     &dto.SkinCoachScoreNotes{Overall: "Má phải ổn, left cheek ok."},
	}
	parsed := &CoachStructuredOutput{
		SummaryNotes: "Má trái và má phải đều khô; both cheeks dry.",
		Strengths:    []string{"Gửi ảnh má trái, left cheek visible."},
		Improvements: []struct {
			Tip string `json:"tip"`
			Why string `json:"why"`
		}{{Tip: "Dưỡng má phải", Why: "Má trái đỏ, right cheek inflamed"}},
		RoutineHints:       []string{"Tối: má phải, right cheek"},
		AvoidOrPatch:       []string{"má trái, left cheek"},
		CareSuggestions:    []CoachCareSuggestion{{Step: "Má phải", Why: "má trái, left cheek"}},
		SafetyReminders:    []string{"Má trái đỏ, left cheek irritated"},
		MedicalDisclaimer:  "Not about má phải or right cheek diagnosis.",
		ProductGuidance:    []dto.ProductGuidanceItem{{Why: "For má trái and left cheek"}},
		ProductSuggestions: []dto.ProductSuggestion{{ProductName: "Serum", Reason: "má phải / right cheek"}},
	}
	ApplyCheekSideCopyAtSave(labels, parsed, nil, "vi")

	var stringsToCheck []string
	for _, k := range []string{"situation_analysis", "concern_alignment", "photo_limited_note", "summary_notes"} {
		if v, ok := labels[k].(string); ok {
			stringsToCheck = append(stringsToCheck, v)
		}
	}
	for _, key := range []string{"strengths", "routine_hints", "avoid_or_patch", "clarify_questions", "visible_observations"} {
		if arr, ok := labels[key].([]string); ok {
			stringsToCheck = append(stringsToCheck, arr...)
		}
	}
	if arr, ok := labels["care_suggestions"].([]CoachCareSuggestion); ok {
		for _, c := range arr {
			stringsToCheck = append(stringsToCheck, c.Step, c.Why)
		}
	}
	if arr, ok := labels["improvements"].([]dto.CoachImprovementItem); ok {
		for _, c := range arr {
			stringsToCheck = append(stringsToCheck, c.Tip, c.Why)
		}
	}
	if arr, ok := labels["product_guidance"].([]dto.ProductGuidanceItem); ok {
		for _, c := range arr {
			stringsToCheck = append(stringsToCheck, c.Why)
		}
	}
	if zn, ok := labels["zone_notes"].([]dto.CoachZoneNote); ok {
		for _, z := range zn {
			stringsToCheck = append(stringsToCheck, z.Note)
		}
	}
	if sn, ok := labels["skin_score_notes"].(*dto.SkinCoachScoreNotes); ok && sn != nil {
		stringsToCheck = append(stringsToCheck, sn.Overall)
	}
	stringsToCheck = append(stringsToCheck, parsed.SummaryNotes)
	stringsToCheck = append(stringsToCheck, parsed.Strengths...)
	stringsToCheck = append(stringsToCheck, parsed.RoutineHints...)
	stringsToCheck = append(stringsToCheck, parsed.AvoidOrPatch...)
	for _, imp := range parsed.Improvements {
		stringsToCheck = append(stringsToCheck, imp.Tip, imp.Why)
	}
	for _, c := range parsed.CareSuggestions {
		stringsToCheck = append(stringsToCheck, c.Step, c.Why)
	}
	stringsToCheck = append(stringsToCheck, parsed.SafetyReminders...)
	stringsToCheck = append(stringsToCheck, parsed.MedicalDisclaimer)
	for _, pg := range parsed.ProductGuidance {
		stringsToCheck = append(stringsToCheck, pg.Why)
	}
	for _, ps := range parsed.ProductSuggestions {
		stringsToCheck = append(stringsToCheck, ps.Reason)
	}

	for _, s := range stringsToCheck {
		assertPolishedCheekCopyClean(t, s)
	}
}

func assertPolishedCheekCopyClean(t *testing.T, s string) {
	t.Helper()
	low := strings.ToLower(s)
	for _, p := range []string{"má trái", "má phải", "left cheek", "right cheek"} {
		if strings.Contains(low, p) {
			t.Fatalf("side wording %q in %q", p, s)
		}
	}
	for _, bad := range []string{"the the", "hai hai", "vùng vùng", "cheek area cheek area", "Cheek area cheek area"} {
		if strings.Contains(strings.ToLower(s), bad) {
			t.Fatalf("glitch %q in %q", bad, s)
		}
	}
	if residualCheekSideWording(s) {
		t.Fatalf("residual cheek side in %q", s)
	}
}
