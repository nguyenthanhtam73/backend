package ai

import (
	"encoding/json"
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
			name: "unknown both adjacent whitespace", in: "Má trái má phải đều khô", known: false,
			want: "Hai bên má đều khô",
		},
		{
			name: "unknown both adjacent và", in: "má trái và má phải hơi khô", known: false,
			want: "Hai bên má hơi khô",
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
			name: "unknown single side in clause", in: "Hôm nay da ổn, chỉ má trái có vài nốt.", known: false,
			want: "Hôm nay da ổn, chỉ vùng má có vài nốt.",
		},
		{
			name: "unknown same side twice", in: "Má trái hơi đỏ. Má trái cũng khô.", known: false,
			want: "Vùng má hơi đỏ. Vùng má cũng khô.",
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
			name: "EN unknown dual clause", in: "Left cheek is red, right cheek is fine.", known: false, en: true,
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
			name: "VI má trái và phải", in: "Má trái và phải hơi khô.", known: false,
			want: "Hai bên má hơi khô.",
		},
		{
			name: "VI hai má trái phải", in: "Hai má trái phải đều ổn.", known: false,
			want: "Hai bên má đều ổn.",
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