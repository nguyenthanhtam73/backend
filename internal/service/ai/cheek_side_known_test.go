package ai

import (
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
)

func TestCheekSideKnown_Rules(t *testing.T) {
	t.Parallel()
	if CheekSideKnown(dto.StoredPhotoContext{}) {
		t.Fatal("no images -> unknown")
	}
	if CheekSideKnown(dto.StoredPhotoContext{Images: []dto.PhotoMetaImage{{Index: 0, Kind: dto.PhotoKindFullFace}}}) {
		t.Fatal("web full face no meta -> unknown")
	}
	f := false
	if !CheekSideKnown(dto.StoredPhotoContext{Images: []dto.PhotoMetaImage{{Index: 0, Mirrored: &f}}}) {
		t.Fatal("explicit mirrored=false -> known")
	}
	tm := true
	if !CheekSideKnown(dto.StoredPhotoContext{Images: []dto.PhotoMetaImage{{Index: 0, Mirrored: &tm}}}) {
		t.Fatal("explicit mirrored=true -> known")
	}
	if !CheekSideKnown(dto.StoredPhotoContext{Images: []dto.PhotoMetaImage{{Index: 0, Camera: "rear"}}}) {
		t.Fatal("rear -> known")
	}
	if !CheekSideKnown(dto.StoredPhotoContext{Images: []dto.PhotoMetaImage{{
		Index: 0, Kind: dto.PhotoKindCloseup, Zone: "left_cheek",
	}}}) {
		t.Fatal("close-up only -> known")
	}
	if CheekSideKnown(dto.StoredPhotoContext{Images: []dto.PhotoMetaImage{{
		Index: 0, Kind: dto.PhotoKindFullFace, Camera: "front",
	}}}) {
		t.Fatal("front without mirrored -> unknown")
	}
}

func TestCheekSide_WebUnknownHidesSides(t *testing.T) {
	t.Parallel()
	labels := map[string]any{}
	coach := &CoachStructuredOutput{
		SituationAnalysis: "Hôm nay má phải của mày đỏ.",
		ZoneNotesRaw:      mustRawJSON(t, []map[string]string{{"zone": "right_cheek", "note": "Má phải trông giống nốt đỏ.", "severity": "mild"}}),
	}
	FilterCoachOutputForCheekSide(coach, nil, "vi")
	ApplyCheckInDetail(labels, coach, visionImageLeftCheek, nil, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	SoftenStoredCheckInCopy(labels, "vi")
	if known, _ := labels["cheek_side_known"].(bool); known {
		t.Fatal("expected unknown")
	}
	if containsCheekSideWording(coach.SituationAnalysis) {
		t.Fatalf("situation %q", coach.SituationAnalysis)
	}
	notes := labels["zone_notes"].([]dto.CoachZoneNote)
	if len(notes) != 1 || !strings.Contains(strings.ToLower(notes[0].Note), "vùng má") {
		t.Fatalf("zone note %#v", notes)
	}
}

func TestCheekSide_FallbackRewritesPhotoEdgeCue(t *testing.T) {
	t.Parallel()
	vision := `{"zone_observations":[{"zone":"left_cheek","cue":"điểm đỏ trên má bên trái ảnh","severity":"mild"}]}`
	labels := map[string]any{}
	ApplyCheckInDetail(labels, nil, vision, nil, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	notes := labels["zone_notes"].([]dto.CoachZoneNote)
	if len(notes) != 1 || containsCheekSideWording(notes[0].Note) {
		t.Fatalf("unknown fallback %#v", notes)
	}
	if !strings.Contains(strings.ToLower(notes[0].Note), "vùng má") {
		t.Fatalf("want vùng má %#v", notes)
	}
	mirrored := false
	photo := photoContextJSON(t, []dto.PhotoMetaImage{{Index: 0, Mirrored: &mirrored}}, nil)
	labels2 := map[string]any{}
	ApplyCheckInDetail(labels2, nil, vision, photo, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	notes2 := labels2["zone_notes"].([]dto.CoachZoneNote)
	if len(notes2) != 1 || !strings.Contains(strings.ToLower(notes2[0].Note), "má phải") {
		t.Fatalf("known swapped fallback %#v", notes2)
	}
	if strings.Contains(strings.ToLower(notes2[0].Note), "ảnh") {
		t.Fatalf("photo-edge wording left %#v", notes2)
	}
}