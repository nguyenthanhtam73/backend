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
			name: "EN known no Vietnamese", in: "Redness on the left side of the photo.", ctx: swapCtx(), known: true, en: true,
			want: "Redness on the right cheek.",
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
			name: "EN unknown dual clause articles", in: "The left cheek is red, the right cheek is fine.", known: false, en: true,
			want: "One cheek is red, the other is fine.",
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
		"cheek_side_known":    false,
		"situation_analysis":  "Má trái đỏ.",
		"concern_alignment":   "Khớp má phải.",
		"photo_limited_note":    "Má trái mờ.",
		"summary_notes":         "Má phải ổn.",
		"strengths":           []string{"Má trái sạch."},
		"routine_hints":       []string{"Sáng: chăm má phải."},
		"avoid_or_patch":      []string{"Đừng chạm má trái."},
		"clarify_questions":   []string{"Má phải có đau không?"},
		"care_suggestions":    []CoachCareSuggestion{{Step: "Dưỡng má trái", Why: "Má phải khô"}},
		"improvements":        []dto.CoachImprovementItem{{Tip: "Chăm má trái", Why: "Má phải đỏ"}},
		"product_guidance":    []dto.ProductGuidanceItem{{Why: "Má trái khô"}},
		"visible_observations": []string{"Má phải hơi đỏ"},
		"zone_notes":          []dto.CoachZoneNote{{Zone: "chin", Note: "Má trái nhẹ."}},
		"skin_score_notes":    &dto.SkinCoachScoreNotes{Overall: "Má phải ổn."},
	}
	parsed := &CoachStructuredOutput{
		SummaryNotes:     "Má trái và má phải đều khô.",
		Strengths:        []string{"Gửi ảnh má trái."},
		Improvements: []struct {
			Tip string `json:"tip"`
			Why string `json:"why"`
		}{{Tip: "Dưỡng má phải", Why: "Má trái đỏ"}},
		RoutineHints:     []string{"Tối: má phải"},
		AvoidOrPatch:     []string{"má trái"},
		CareSuggestions:  []CoachCareSuggestion{{Step: "Má phải", Why: "má trái"}},
	}
	ApplyCheekSideCopyAtSave(labels, parsed, nil, "vi")
	assertNoCheekSides(t, labels["situation_analysis"].(string))
	assertNoCheekSides(t, parsed.SummaryNotes)
	assertNoCheekSides(t, parsed.Improvements[0].Tip)
	improvements, _ := labels["improvements"].([]dto.CoachImprovementItem)
	assertNoCheekSides(t, improvements[0].Tip)
	for _, f := range []string{
		labels["situation_analysis"].(string),
		labels["concern_alignment"].(string),
		labels["photo_limited_note"].(string),
		labels["summary_notes"].(string),
		parsed.SummaryNotes,
	} {
		assertNoCheekSides(t, f)
	}
}

func assertNoCheekSides(t *testing.T, s string) {
	t.Helper()
	low := strings.ToLower(s)
	for _, p := range []string{"má trái", "má phải", "left cheek", "right cheek"} {
		if strings.Contains(low, p) {
			t.Fatalf("side wording in %q", s)
		}
	}
}