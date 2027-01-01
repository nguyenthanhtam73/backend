package ai

import (
	"bytes"
	"encoding/json"
)

// photoAssessmentObject is the expected JSON object shape under photo_assessment.
type photoAssessmentObject struct {
	Lighting     string          `json:"lighting"`
	AngleClarity string          `json:"angle_clarity"`
	Limitations  string          `json:"limitations"`
	MakeupFilter json.RawMessage `json:"makeup_filter"`
}

// parsePhotoAssessmentObject decodes photo_assessment when it is a JSON object.
// String, array, number, null, empty, and malformed values return ok=false.
func parsePhotoAssessmentObject(raw json.RawMessage) (photoAssessmentObject, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return photoAssessmentObject{}, false
	}
	var obj photoAssessmentObject
	if err := json.Unmarshal(raw, &obj); err != nil {
		return photoAssessmentObject{}, false
	}
	return obj, true
}

func photoAssessmentMakeupFilterRaw(photoAssessment json.RawMessage) json.RawMessage {
	obj, ok := parsePhotoAssessmentObject(photoAssessment)
	if !ok {
		return nil
	}
	return obj.MakeupFilter
}

func marshalPhotoAssessmentObject(obj photoAssessmentObject) json.RawMessage {
	b, err := json.Marshal(obj)
	if err != nil {
		return nil
	}
	return b
}