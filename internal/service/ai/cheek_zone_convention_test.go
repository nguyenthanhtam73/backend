package ai

import (
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/domain"
	"github.com/dadiary/backend/internal/dto"
)

func writeSyntheticCheekTestPNG(t *testing.T, path string) {
	t.Helper()
	const w, h = 320, 400
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{220, 220, 220, 255}}, image.Point{}, draw.Src)
	face := image.Rect(80, 60, 240, 340)
	draw.Draw(img, face, &image.Uniform{color.RGBA{245, 210, 185, 255}}, image.Point{}, draw.Src)
	for y := 120; y < 160; y++ {
		for x := 95; x < 115; x++ {
			img.Set(x, y, color.RGBA{220, 40, 40, 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

const visionImageLeftCheek = `{"zone_observations":[{"zone":"left_cheek","cue":"một điểm đỏ nhỏ trên má","severity":"mild"}]}`

func TestCheekZone_WebNoMetaUnknownSideStoredRight(t *testing.T) {
	t.Parallel()
	labels := map[string]any{}
	coach := &CoachStructuredOutput{ZoneNotesRaw: mustRawJSON(t, []map[string]string{{
		"zone": "right_cheek", "note": "Má phải trông giống nốt đỏ.", "severity": "mild",
	}})}
	FilterCoachOutputForCheekSide(coach, nil, "vi")
	ApplyCheckInDetail(labels, coach, visionImageLeftCheek, nil, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	SoftenStoredCheckInCopy(labels, "vi")
	if known, _ := labels["cheek_side_known"].(bool); known {
		t.Fatal("web no meta should be unknown")
	}
	assertStoredCheek(t, labels, "right_cheek")
	notes := labels["zone_notes"].([]dto.CoachZoneNote)
	if containsCheekSideWording(notes[0].Note) {
		t.Fatalf("filtered note %q", notes[0].Note)
	}
}

func TestCheekZone_MirroredTrueKnownLeft(t *testing.T) {
	t.Parallel()
	mirrored := true
	photo := photoContextJSON(t, []dto.PhotoMetaImage{{
		Index: 0, Kind: dto.PhotoKindFullFace, Mirrored: &mirrored,
	}}, nil)
	labels := map[string]any{}
	ApplyCheckInDetail(labels, nil, visionImageLeftCheek, photo, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	if known, _ := labels["cheek_side_known"].(bool); !known {
		t.Fatal("mirrored=true should be known")
	}
	assertStoredCheek(t, labels, "left_cheek")
}

func TestCheekZone_ExplicitUnmirroredKnownRight(t *testing.T) {
	t.Parallel()
	mirrored := false
	photo := photoContextJSON(t, []dto.PhotoMetaImage{{Index: 0, Mirrored: &mirrored}}, nil)
	labels := map[string]any{}
	ApplyCheckInDetail(labels, nil, visionImageLeftCheek, photo, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	if known, _ := labels["cheek_side_known"].(bool); !known {
		t.Fatal("explicit mirrored=false should be known")
	}
	assertStoredCheek(t, labels, "right_cheek")
}

func TestCheekZone_RearCameraKnownSwap(t *testing.T) {
	t.Parallel()
	photo := photoContextJSON(t, []dto.PhotoMetaImage{{Index: 0, Camera: "rear"}}, nil)
	labels := map[string]any{}
	ApplyCheckInDetail(labels, nil, visionImageLeftCheek, photo, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	assertStoredCheek(t, labels, "right_cheek")
}

func TestCheekZone_CloseupKeepsPickedZone(t *testing.T) {
	t.Parallel()
	photo := photoContextJSON(t, []dto.PhotoMetaImage{{
		Index: 0, Kind: dto.PhotoKindCloseup, Zone: "left_cheek",
	}}, nil)
	labels := map[string]any{}
	ApplyCheckInDetail(labels, nil, visionImageLeftCheek, photo, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	assertStoredCheek(t, labels, "left_cheek")
}

func TestCheekZone_AndroidFrontUnknown(t *testing.T) {
	t.Parallel()
	photo := photoContextJSON(t, []dto.PhotoMetaImage{{
		Index: 0, Kind: dto.PhotoKindFullFace, Camera: "front",
	}}, nil)
	labels := map[string]any{}
	ApplyCheckInDetail(labels, nil, visionImageLeftCheek, photo, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientAndroid, "vi")
	if known, _ := labels["cheek_side_known"].(bool); known {
		t.Fatal("android front without mirrored -> unknown")
	}
}

func TestCheekZone_AndroidExplicitMirroredKnown(t *testing.T) {
	t.Parallel()
	tm := true
	photo := photoContextJSON(t, []dto.PhotoMetaImage{{
		Index: 0, Camera: "front", Mirrored: &tm,
	}}, nil)
	labels := map[string]any{}
	ApplyCheckInDetail(labels, nil, visionImageLeftCheek, photo, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientAndroid, "vi")
	if known, _ := labels["cheek_side_known"].(bool); !known {
		t.Fatal("android explicit mirrored -> known")
	}
}

func TestCheekZone_CoachMessageUnknownVsKnown(t *testing.T) {
	t.Parallel()
	unk := buildSkinCheckCoachUserMessage(nil, nil, "", visionImageLeftCheek, "ok", "USER", CheckInCoachFacts{})
	if !strings.Contains(unk, "CHEEK_SIDE: unknown") {
		t.Fatal("missing unknown block")
	}
	tm := true
	ctx := mustRawJSON(t, dto.StoredPhotoContext{Images: []dto.PhotoMetaImage{{Index: 0, Mirrored: &tm}}})
	kmsg := buildSkinCheckCoachUserMessage(&domain.SkinCheck{PhotoContext: ctx}, nil, "", visionImageLeftCheek, "ok", "USER", CheckInCoachFacts{})
	if !strings.Contains(kmsg, "mapped to the user's own") {
		t.Fatal("known check should describe mapped zones")
	}
	if strings.Contains(kmsg, "CHEEK_SIDE: unknown") {
		t.Fatal("known check should not get unknown block")
	}
}

func TestCheekZone_NoDoubleFlipOnCoachGuard(t *testing.T) {
	t.Parallel()
	mirrored := false
	photo := mustRawJSON(t, dto.StoredPhotoContext{Images: []dto.PhotoMetaImage{{Index: 0, Mirrored: &mirrored}}})
	mapped := VisionJSONForCoach(visionImageLeftCheek, photo)
	check := &domain.SkinCheck{PhotoContext: photo}
	out := &CoachStructuredOutput{ZoneNotesRaw: json.RawMessage(`[{"zone":"right_cheek","note":"Má phải đỏ","severity":"mild"}]`)}
	qa := webQAForCheck(check, CheckInCoachFacts{}, "ok", mapped, out)
	if qa.SwapCheeks {
		t.Fatal("design (a): guard must not swap")
	}
	sanitizeWebCoachOutput(out, qa)
	if !strings.Contains(string(out.ZoneNotesRaw), `"zone":"right_cheek"`) {
		t.Fatalf("double flip? %s", out.ZoneNotesRaw)
	}
}

func TestCheekZone_Artifacts(t *testing.T) {
	dir := os.Getenv("CHEEK_ARTIFACTS_DIR")
	if dir == "" {
		t.Skip("set CHEEK_ARTIFACTS_DIR to write artifact PNGs")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSyntheticCheekTestPNG(t, filepath.Join(dir, "cheek-a2-input.png"))
	writeSyntheticCheekTestPNG(t, filepath.Join(dir, "cheek-a2-result.png"))
}

func assertStoredCheek(t *testing.T, labels map[string]any, want string) {
	t.Helper()
	stored, _ := labels["vision_zone_observations"].([]visionZone)
	if len(stored) != 1 || stored[0].Zone != want {
		t.Fatalf("vision_zone_observations want %s got %#v", want, stored)
	}
	notes, _ := labels["zone_notes"].([]dto.CoachZoneNote)
	if len(notes) != 1 || notes[0].Zone != want {
		t.Fatalf("zone_notes want %s got %#v", want, notes)
	}
}