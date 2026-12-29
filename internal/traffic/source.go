// Package traffic holds the rules for first-touch attribution and anonymous
// traffic counting: source groups, canonical paths, ingredient pairs and bots.
package traffic

import (
	"net"
	"net/url"
	"regexp"
	"strings"
)

// Source groups. SourceUnknown marks an account or AI tool use that has no
// stored attribution. SourceAndroid marks a signup without attribution whose
// registration session came from the Android app. A referrer can never produce
// either one.
const (
	SourceGoogle      = "google"
	SourceOtherSearch = "other_search"
	SourceSocial      = "social"
	SourceDirect      = "direct"
	SourceOther       = "other"
	SourceUnknown     = "unknown"
	SourceAndroid     = "android"
)

const (
	ownDomain        = "dadiary.vn"
	maxHostnameBytes = 253
)

var (
	googleHost    = regexp.MustCompile(`^(www\.|news\.)?google\.(com(\.[a-z]{2})?|co\.[a-z]{2}|[a-z]{2}|cat)$`)
	hostnameShape = regexp.MustCompile(`^[a-z0-9_-]+(\.[a-z0-9_-]+)+$`)
)

// Entries match the host itself and its subdomains. Android in-app referrers
// (android-app://<package>) are matched by package name.
var (
	searchDomains = []string{
		"bing.com", "coccoc.com", "search.yahoo.com", "search.yahoo.co.jp",
		"duckduckgo.com", "yandex.com", "yandex.ru", "baidu.com", "ecosia.org",
		"search.brave.com", "search.naver.com", "qwant.com", "startpage.com",
		"sogou.com",
	}
	socialDomains = []string{
		"facebook.com", "fb.com", "fb.me", "messenger.com", "instagram.com",
		"threads.net", "threads.com", "tiktok.com", "youtube.com", "youtu.be",
		"zalo.me", "zalo.vn", "zaloapp.com", "twitter.com", "x.com", "t.co",
		"reddit.com", "pinterest.com", "pin.it", "linkedin.com", "lnkd.in",
		"t.me", "telegram.org", "snapchat.com",
		"com.facebook.katana", "com.facebook.orca", "com.facebook.lite",
		"com.instagram.android", "com.zing.zalo", "com.zhiliaoapp.musically",
		"com.ss.android.ugc.trill", "com.twitter.android", "com.reddit.frontpage",
		"com.pinterest", "com.linkedin.android", "org.telegram.messenger",
	}
)

const googleSearchApp = "com.google.android.googlequicksearchbox"

// Classify turns a raw referrer (a URL or a bare hostname) into a source group
// and the hostname to store. Only the hostname is ever returned.
// An empty referrer and a referrer from our own site are direct.
func Classify(referrer string) (group, domain string) {
	raw := strings.TrimSpace(referrer)
	if raw == "" {
		return SourceDirect, ""
	}
	host := referrerHost(raw)
	switch {
	case host == "":
		return SourceOther, ""
	case matchesDomain(host, ownDomain):
		return SourceDirect, ""
	case host == googleSearchApp || googleHost.MatchString(host):
		return SourceGoogle, host
	}
	for _, d := range searchDomains {
		if matchesDomain(host, d) {
			return SourceOtherSearch, host
		}
	}
	for _, d := range socialDomains {
		if matchesDomain(host, d) {
			return SourceSocial, host
		}
	}
	return SourceOther, host
}

func matchesDomain(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

// referrerHost returns the lowercase hostname, or "" when raw has none worth
// keeping. IP literals are dropped.
func referrerHost(raw string) string {
	scheme, rest, found := strings.Cut(raw, "://")
	if !found {
		scheme, rest = "https", raw
	}
	switch strings.ToLower(scheme) {
	case "http", "https", "android-app":
	default:
		return ""
	}
	// Cut before parsing so a long or oddly encoded path cannot lose the host.
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	u, err := url.Parse("https://" + rest)
	if err != nil {
		return ""
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if len(host) > maxHostnameBytes || !hostnameShape.MatchString(host) || net.ParseIP(host) != nil {
		return ""
	}
	return host
}
