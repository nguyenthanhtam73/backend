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
			name: "unknown soften and collapse", in: "Má trái hơi đỏ, vùng má phải ổn", known: false,
			want: "Vùng má hơi đỏ, vùng má ổn",
		},
		{
			name: "unknown mát unchanged", in: "Da mát, má trái đỏ", known: false,
			want: "Da mát, vùng má đỏ",
		},
		{
			name: "EN known no Vietnamese", in: "Redness on the left side of the photo.", ctx: swapCtx(), known: true, en: true,
			want: "Redness on the right cheek.",
		},
		{
			name: "EN unknown left cheek", in: "Small spot on the left cheek.", known: false, en: true,
			want: "Small spot on the cheek area.",
		},
		{
			name: "EN unknown sentence start", in: "Left cheek looks dry.", known: false, en: true,
			want: "Cheek area looks dry.",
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