package traffic

import (
	"strings"
	"testing"
)

func TestClassify(t *testing.T) {
	cases := []struct{ referrer, group, domain string }{
		{"", SourceDirect, ""},
		{"  ", SourceDirect, ""},
		{"https://www.google.com/", SourceGoogle, "www.google.com"},
		{"https://google.com.vn/search?q=mun+an#x", SourceGoogle, "google.com.vn"},
		{"https://WWW.GOOGLE.CO.JP./", SourceGoogle, "www.google.co.jp"},
		{"google.de", SourceGoogle, "google.de"},
		{"android-app://com.google.android.googlequicksearchbox/", SourceGoogle, "com.google.android.googlequicksearchbox"},
		{"https://mail.google.com/", SourceOther, "mail.google.com"},
		{"https://accounts.google.com/", SourceOther, "accounts.google.com"},
		{"android-app://com.google.android.gm/", SourceOther, "com.google.android.gm"},
		{"https://google.com.evil.example/", SourceOther, "google.com.evil.example"},
		{"https://notgoogle.com/", SourceOther, "notgoogle.com"},
		{"https://www.bing.com/search?q=a", SourceOtherSearch, "www.bing.com"},
		{"https://coccoc.com/", SourceOtherSearch, "coccoc.com"},
		{"https://vn.search.yahoo.com/", SourceOtherSearch, "vn.search.yahoo.com"},
		{"https://duckduckgo.com/", SourceOtherSearch, "duckduckgo.com"},
		{"https://mail.yahoo.com/", SourceOther, "mail.yahoo.com"},
		{"https://l.facebook.com/l.php?u=x", SourceSocial, "l.facebook.com"},
		{"https://www.tiktok.com/", SourceSocial, "www.tiktok.com"},
		{"https://t.co/abc", SourceSocial, "t.co"},
		{"android-app://com.zing.zalo/", SourceSocial, "com.zing.zalo"},
		{"https://dropbox.com/", SourceOther, "dropbox.com"},
		{"https://dadiary.vn/guides", SourceDirect, ""},
		{"https://www.dadiary.vn/", SourceDirect, ""},
		{"https://user:secret@blog.example.org:8443/p?email=a@b.co", SourceOther, "blog.example.org"},
		{"https://192.168.1.10/", SourceOther, ""},
		{"https://[::1]/", SourceOther, ""},
		{"javascript://alert(1)", SourceOther, ""},
		{"about:blank", SourceOther, ""},
		{"null", SourceOther, ""},
		{"https://bad host/", SourceOther, ""},
		{"https://a\x00b.com/", SourceOther, ""},
		{"https://" + strings.Repeat("a.", 200) + "com/", SourceOther, ""},
		{"https://google.com/" + strings.Repeat("q", 100_000), SourceGoogle, "google.com"},
	}
	for _, tc := range cases {
		group, domain := Classify(tc.referrer)
		if group != tc.group || domain != tc.domain {
			t.Errorf("Classify(%.80q) = %q, %q; want %q, %q", tc.referrer, group, domain, tc.group, tc.domain)
		}
	}
}

func TestNormalizePath(t *testing.T) {
	cases := []struct {
		in, want string
		slug, ok bool
	}{
		{"/", "/", false, true},
		{"/?utm_source=x&email=a@b.co", "/", false, true},
		{"/en", "/en", false, true},
		{"/vi/pricing", "/pricing", false, true},
		{"/en/guides/mun-an/?q=1#top", "/en/guides/mun-an", true, true},
		{"/Guides/Mun-An", "/guides/mun-an", true, true},
		{"/guides", "/guides", false, true},
		{"/tools/kiem-tra-dung-chung-my-pham?a=bha&b=aha", "/tools/kiem-tra-dung-chung-my-pham", true, true},
		{"/share/skin-review/abc123def4", "/share/skin-review/abc123def4", true, true},
		{"/share/skin-review/no", "/share", false, true},
		{"/caro/invite/SeCrEt.Token_value", "/caro/invite", false, true},
		{"/check-in/a@b.co", "/check-in", false, true},
		{"/gioi-thieu-be-da", "/gioi-thieu-be-da", false, true},
		{"/ve-dadiary?utm=x", "/ve-dadiary", false, true},
		{"/en/gioi-thieu-be-da", "/en/gioi-thieu-be-da", false, true},
		{"/en/ve-dadiary/child", "/en/ve-dadiary", false, true},
		{"/payment/success", "/payment/success", false, true},
		{"/payment/INV-123", "/payment", false, true},
		{"/guides/a@b.co", OtherPath, false, true},
		{"/guides/a/b", OtherPath, false, true},
		{"/guides/" + strings.Repeat("a", 65), OtherPath, false, true},
		{"/wp-admin", OtherPath, false, true},
		{"/en/random-junk", OtherPath, false, true},
		{"/admin/users", OtherPath, false, true},
		{"", "", false, false},
		{"guides", "", false, false},
		{"//evil.example/x", "", false, false},
		{"https://dadiary.vn/guides", "", false, false},
		{"/" + strings.Repeat("a", MaxPathBytes), "", false, false},
	}
	for _, tc := range cases {
		got, ok := NormalizePath(tc.in)
		if ok != tc.ok || got.Value != tc.want || got.Slug != tc.slug {
			t.Errorf("NormalizePath(%.80q) = %+v, %v; want %q slug=%v ok=%v", tc.in, got, ok, tc.want, tc.slug, tc.ok)
		}
	}
}

func TestIsGuidePath(t *testing.T) {
	for path, want := range map[string]bool{
		"/guides": true, "/en/guides": true, "/guides/mun-an": true,
		"/en/guides/mun-an": true, "/pricing": false, "/other": false, "": false,
	} {
		if got := IsGuidePath(path); got != want {
			t.Errorf("IsGuidePath(%q) = %v", path, got)
		}
	}
}

func TestIngredientPair(t *testing.T) {
	for _, tc := range []struct {
		a, b, want string
		ok         bool
	}{
		{"retinol", "bha", "bha+retinol", true},
		{"bha", "retinol", "bha+retinol", true},
		{"SPF", " spf ", "spf+spf", true},
		{"vitamin-c", "niacinamide", "vitamin-c+niacinamide", true},
		{"bha", "", "", false},
		{"bha", "CeraVe lotion", "", false},
	} {
		got, ok := IngredientPair(tc.a, tc.b)
		if got != tc.want || ok != tc.ok {
			t.Errorf("IngredientPair(%q, %q) = %q, %v", tc.a, tc.b, got, ok)
		}
	}
}

func TestDetectedPair(t *testing.T) {
	cases := []struct {
		item1, item2 []string
		want         string
	}{
		{[]string{"Retinol 0.3%"}, []string{"Salicylic Acid"}, "bha+retinol"},
		{[]string{"BHA", "salicylic acid"}, []string{"Vitamin C"}, "bha+vitamin-c"},
		{[]string{"Ethyl Ascorbic Acid", "Hyaluronic Acid"}, []string{"Vitamin B5 (Panthenol)"}, "vitamin-c+b5"},
		{[]string{"Kem chống nắng SPF50"}, []string{"Benzoyl peroxide"}, "bpo+spf"},
		{[]string{"Retinol", "Niacinamide"}, []string{"AHA"}, ""},
		{[]string{"Hyaluronic acid"}, []string{"AHA"}, ""},
		{[]string{"Bahama extract"}, []string{"AHA"}, ""},
		{nil, nil, ""},
	}
	for _, tc := range cases {
		if got := DetectedPair(tc.item1, tc.item2); got != tc.want {
			t.Errorf("DetectedPair(%v, %v) = %q, want %q", tc.item1, tc.item2, got, tc.want)
		}
	}
}

func TestIsBot(t *testing.T) {
	bots := []string{
		"", "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)",
		"Mozilla/5.0 (compatible; bingbot/2.0)", "facebookexternalhit/1.1",
		"Mozilla/5.0 HeadlessChrome/126.0", "curl/8.5.0", "python-requests/2.31", "Go-http-client/2.0",
		"Mozilla/5.0 (Linux; Android 11) Chrome-Lighthouse",
	}
	for _, ua := range bots {
		if !IsBot(ua) {
			t.Errorf("IsBot(%q) = false", ua)
		}
	}
	humans := []string{
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1",
		"Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36",
		"Mozilla/5.0 (Linux; Android 12; CUBOT P60) AppleWebKit/537.36 Chrome/126.0.0.0 Mobile Safari/537.36",
		"Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 Chrome/126.0 Mobile Safari/537.36 Zalo iOS/1.0",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 [FBAN/FBIOS;FBAV/400]",
	}
	for _, ua := range humans {
		if IsBot(ua) {
			t.Errorf("IsBot(%q) = true", ua)
		}
	}
}
