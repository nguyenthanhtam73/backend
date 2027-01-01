package adminstats

import "testing"

func TestRegistrationSourceOrganicSubsets(t *testing.T) {
	sp := func(s string) *string { return &s }
	cases := []struct {
		name      string
		source    *string
		medium    *string
		fb, tt    *string
		want      string
		wantTokO  bool
		wantFBO   bool
	}{
		{
			name: "tiktok organic", source: sp("tiktok"), medium: sp("organic"),
			want: sourceTikTok, wantTokO: true,
		},
		{
			name: "tiktok paid ttclid", source: sp("tiktok"), medium: sp("organic"), tt: sp("tt.clid"),
			want: sourceTikTok,
		},
		{
			name: "tiktok organic plus fbclid paid", source: sp("tiktok"), medium: sp("organic"), fb: sp("IwAR"),
			want: sourceTikTok,
		},
		{
			name: "facebook organic", source: sp("facebook"), medium: sp("organic"),
			want: sourceFacebook, wantFBO: true,
		},
		{
			name: "facebook organic medium padded", source: sp("ig"), medium: sp(" ORGANIC "),
			want: sourceFacebook, wantFBO: true,
		},
		{
			name: "facebook paid fbclid", source: sp("facebook"), medium: sp("organic"), fb: sp("IwAR"),
			want: sourceFacebook,
		},
		{
			name: "threads organic medium", source: sp("threads"), medium: sp("organic"),
			want: sourceThreads,
		},
		{
			name: "threads with fbclid", source: sp("threads"), medium: sp("organic"), fb: sp("IwAR"),
			want: sourceFacebook,
		},
		{name: "other", source: sp("google"), medium: sp("organic"), want: sourceOther},
		{name: "none", medium: sp("organic"), want: sourceNone},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyRegistrationSource(tc.source, tc.fb, tc.tt)
			if got != tc.want {
				t.Fatalf("primary=%s want %s", got, tc.want)
			}
			org := organicAttribution(tc.medium, tc.fb, tc.tt)
			tokO := got == sourceTikTok && org
			fbO := got == sourceFacebook && org
			if tokO != tc.wantTokO || fbO != tc.wantFBO {
				t.Fatalf("organic tiktok=%v facebook=%v want %v %v", tokO, fbO, tc.wantTokO, tc.wantFBO)
			}
		})
	}
}