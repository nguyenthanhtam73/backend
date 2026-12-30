package traffic

import (
	"slices"
	"strings"
	"unicode"
)

// Event names stored in traffic_daily_counts.
const (
	EventVisit          = "visit"
	EventGuideView      = "guide_view"
	EventToolUse        = "tool_use"
	EventSignupCTAClick = "signup_cta_click"
	// Browser handoffs are counted by the server only.
	EventHandoffCreated   = "handoff_created"
	EventHandoffCompleted = "handoff_completed"
)

// Compatibility tool tiers. The client reports free uses only; AI uses are
// counted by the server.
const (
	TierFree = "free"
	TierAI   = "ai"
)

// IngredientIDs mirrors INGREDIENT_IDS in the frontend
// (lib/tools/compatibility/pairs.ts). The order fixes how a pair is written.
var IngredientIDs = []string{
	"bha", "aha", "retinol", "vitamin-c", "niacinamide",
	"bpo", "azelaic", "b5", "peptide", "spf",
}

// IngredientPair returns the unordered pair as "a+b" in IngredientIDs order.
// ok is false when either id is unknown.
func IngredientPair(a, b string) (string, bool) {
	i := slices.Index(IngredientIDs, strings.ToLower(strings.TrimSpace(a)))
	j := slices.Index(IngredientIDs, strings.ToLower(strings.TrimSpace(b)))
	if i < 0 || j < 0 {
		return "", false
	}
	if i > j {
		i, j = j, i
	}
	return IngredientIDs[i] + "+" + IngredientIDs[j], true
}

// activeAliases maps names the AI model writes to IngredientIDs. Short names
// must be a whole word; the rest may appear inside a longer word.
var activeAliases = []struct {
	id    string
	words []string
	parts []string
}{
	{"bha", []string{"bha"}, []string{"salicylic"}},
	{"aha", []string{"aha"}, []string{"glycolic", "lactic", "mandelic"}},
	{"retinol", nil, []string{"retino", "retinal", "retinyl", "tretinoin", "adapalene"}},
	{"vitamin-c", nil, []string{"vitamin c", "vitamin-c", "ascorb"}},
	{"niacinamide", nil, []string{"niacinamide"}},
	{"bpo", []string{"bpo"}, []string{"benzoyl peroxide"}},
	{"azelaic", nil, []string{"azelaic"}},
	{"b5", []string{"b5"}, []string{"panthenol"}},
	{"peptide", nil, []string{"peptide"}},
	{"spf", nil, []string{"spf", "sunscreen", "chống nắng"}},
}

// singleActive returns the one known ingredient named in actives, or "" when
// none or several are.
func singleActive(actives []string) string {
	found := ""
	for _, name := range actives {
		name = strings.ToLower(name)
		words := strings.FieldsFunc(name, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})
		for _, alias := range activeAliases {
			named := slices.ContainsFunc(alias.words, func(w string) bool { return slices.Contains(words, w) }) ||
				slices.ContainsFunc(alias.parts, func(p string) bool { return strings.Contains(name, p) })
			if !named {
				continue
			}
			if found != "" && found != alias.id {
				return ""
			}
			found = alias.id
		}
	}
	return found
}

// DetectedPair is the ingredient pair of an AI check, or "" unless each side
// names exactly one known ingredient. Only IngredientIDs can come out.
func DetectedPair(item1, item2 []string) string {
	pair, _ := IngredientPair(singleActive(item1), singleActive(item2))
	return pair
}

var botMarkers = []string{
	"bot", "crawl", "spider", "slurp", "headless", "lighthouse", "curl/",
	"wget/", "python", "go-http-client", "okhttp", "axios", "node-fetch",
	"undici", "scrapy", "phantomjs", "puppeteer", "playwright", "selenium",
	"facebookexternalhit", "meta-externalagent", "preview", "pingdom",
	"uptime", "monitor", "google-inspectiontool",
}

// IsBot is a best-effort User-Agent check. An empty User-Agent is a bot.
// The User-Agent is only inspected; it is never stored.
func IsBot(userAgent string) bool {
	ua := strings.ToLower(strings.TrimSpace(userAgent))
	if ua == "" {
		return true
	}
	// Cubot is an Android phone maker.
	ua = strings.ReplaceAll(ua, "cubot", "")
	for _, marker := range botMarkers {
		if strings.Contains(ua, marker) {
			return true
		}
	}
	return false
}
