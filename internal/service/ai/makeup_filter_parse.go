package ai

import (
	"encoding/json"
	"strings"
)

// parseMakeupFilterJSONValue reads makeup_filter only when the JSON value is a string.
// Any other type (bool, number, object, null) is treated as missing.
func parseMakeupFilterJSONValue(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	trim := strings.TrimSpace(string(raw))
	if trim == "" || trim == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return normLower(strings.TrimSpace(s))
}
