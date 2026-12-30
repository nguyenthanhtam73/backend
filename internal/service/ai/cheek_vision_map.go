package ai

import (
	"encoding/json"
	"strings"

	"github.com/dadiary/backend/internal/dto"
)

// mapVisionZonesToUserCheeks maps image-edge cheek keys onto the user's face
// using ShouldSwapCheeks (default swap for unmirrored / unknown; skip when
// mirrored=true or close-up-only). Non-cheek zones are unchanged.
func mapVisionZonesToUserCheeks(zones []visionZone, doc dto.StoredPhotoContext) []visionZone {
	if len(zones) == 0 || !ShouldSwapCheeks(doc) {
		return zones
	}
	keep := UserPickedCloseupZone(doc)
	out := make([]visionZone, len(zones))
	copy(out, zones)
	for i := range out {
		if keep != "" && strings.EqualFold(out[i].Zone, keep) {
			continue
		}
		out[i].Zone = flipZoneKey(out[i].Zone)
	}
	return out
}

// VisionJSONForCoach rewrites zone_observations in a vision JSON blob onto the
// user's cheeks before the text coach reads it. Raw vision from the model stays
// image-edge; this runs once per check-in for the coach user message only.
func VisionJSONForCoach(visionRaw string, photoCtx json.RawMessage) string {
	trimmed := strings.TrimSpace(visionRaw)
	if trimmed == "" {
		return visionRaw
	}
	zones := zoneObservationValues(trimmed)
	if len(zones) == 0 {
		return visionRaw
	}
	doc := dto.DecodePhotoContext(photoCtx)
	mapped := mapVisionZonesToUserCheeks(zones, doc)
	if zoneListsEqual(zones, mapped) {
		return visionRaw
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil || payload == nil {
		return visionRaw
	}
	items := make([]map[string]string, len(mapped))
	for i, z := range mapped {
		items[i] = map[string]string{
			"zone":     z.Zone,
			"cue":      z.Cue,
			"severity": z.Severity,
		}
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return visionRaw
	}
	payload["zone_observations"] = raw
	out, err := json.Marshal(payload)
	if err != nil {
		return visionRaw
	}
	return string(out)
}

func zoneListsEqual(a, b []visionZone) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Zone != b[i].Zone || a[i].Cue != b[i].Cue || a[i].Severity != b[i].Severity {
			return false
		}
	}
	return true
}