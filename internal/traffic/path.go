package traffic

import (
	"regexp"
	"strings"
)

const (
	// MaxPathBytes is the longest path (query and fragment removed) that is kept.
	MaxPathBytes = 200
	// OtherPath stands for a page outside the known sections.
	OtherPath = "/other"
)

var (
	contentSlug    = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	skinReviewSlug = regexp.MustCompile(`^[a-z0-9]{6,32}$`)
)

const maxContentSlugBytes = 64

// Sections of the frontend whose sub-paths are not reported.
var flatSections = map[string]bool{
	"delete-account": true, "login": true, "register": true, "pricing": true,
	"privacy": true, "terms": true, "check-in": true, "onboarding": true,
	"progress": true, "routine": true, "cabinet": true, "wardrobe": true,
	"be-da": true, "goc-binh-yen": true, "gioi-thieu-be-da": true, "ve-dadiary": true,
	"me": true, "settings": true, "feedback": true,
}

// Path is a canonical site path.
type Path struct {
	Value string
	// Slug is true when Value ends in a content slug, so the set of possible
	// values is open ended.
	Slug bool
}

// NormalizePath drops the query string and fragment and maps a site path onto
// the known frontend routes. The /en prefix is kept and /vi is removed.
// ok is false when raw is not a usable path.
func NormalizePath(raw string) (Path, bool) {
	raw = strings.TrimSpace(raw)
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw = raw[:i]
	}
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || len(raw) > MaxPathBytes {
		return Path{}, false
	}
	var segments []string
	if trimmed := strings.Trim(strings.ToLower(raw), "/"); trimmed != "" {
		segments = strings.Split(trimmed, "/")
	}

	prefix := ""
	if len(segments) > 0 && (segments[0] == "en" || segments[0] == "vi") {
		if segments[0] == "en" {
			prefix = "/en"
		}
		segments = segments[1:]
	}
	if len(segments) == 0 {
		if prefix != "" {
			return Path{Value: prefix}, true
		}
		return Path{Value: "/"}, true
	}

	section, rest := segments[0], segments[1:]
	fixed := func(p string) (Path, bool) { return Path{Value: prefix + p}, true }
	slug := func(p string) (Path, bool) { return Path{Value: prefix + p, Slug: true}, true }
	other := Path{Value: OtherPath}

	switch {
	case section == "guides" || section == "tools":
		if len(rest) == 0 {
			return fixed("/" + section)
		}
		if len(rest) == 1 && len(rest[0]) <= maxContentSlugBytes && contentSlug.MatchString(rest[0]) {
			return slug("/" + section + "/" + rest[0])
		}
	case section == "share":
		if len(rest) == 2 && rest[0] == "skin-review" && skinReviewSlug.MatchString(rest[1]) {
			return slug("/share/skin-review/" + rest[1])
		}
		return fixed("/share")
	case section == "caro":
		// The rest of the path is an invite token.
		return fixed("/caro/invite")
	case section == "payment":
		if len(rest) == 1 && (rest[0] == "success" || rest[0] == "cancel" || rest[0] == "error") {
			return fixed("/payment/" + rest[0])
		}
		return fixed("/payment")
	case flatSections[section]:
		return fixed("/" + section)
	}
	return other, true
}

// IsGuidePath reports whether a canonical path is the guide index or an article.
func IsGuidePath(path string) bool {
	path = strings.TrimPrefix(path, "/en")
	return path == "/guides" || strings.HasPrefix(path, "/guides/")
}
