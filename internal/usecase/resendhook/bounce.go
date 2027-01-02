package resendhook

import (
	"encoding/json"
	"strings"
)

func shouldSuppressBounce(bounceType string) bool {
	if strings.TrimSpace(bounceType) == "" {
		return true
	}
	return bounceTypeSuppresses(bounceType)
}

func bounceTypeSuppresses(bounceType string) bool {
	t := strings.ToLower(strings.TrimSpace(bounceType))
	switch t {
	case "permanent", "hard", "blocked", "suppress":
		return true
	case "temporary", "soft", "transient", "undetermined":
		return false
	default:
		return strings.Contains(t, "permanent") || strings.Contains(t, "hard")
	}
}

func recipientFromEvent(payload resendEvent) string {
	for _, addr := range payload.recipientEmails() {
		if addr != "" {
			return addr
		}
	}
	return ""
}

func (e resendEvent) recipientEmails() []string {
	if len(e.Data.To) == 0 {
		return nil
	}
	raw := strings.TrimSpace(string(e.Data.To))
	if raw == "" || raw == "null" {
		return nil
	}
	if raw[0] == '"' {
		var s string
		if err := json.Unmarshal(e.Data.To, &s); err != nil {
			return nil
		}
		if t := strings.TrimSpace(s); t != "" {
			return []string{t}
		}
		return nil
	}
	var arr []string
	if err := json.Unmarshal(e.Data.To, &arr); err != nil {
		return nil
	}
	var out []string
	for _, x := range arr {
		if t := strings.TrimSpace(x); t != "" {
			out = append(out, t)
		}
	}
	return out
}
