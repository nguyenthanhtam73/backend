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

// Red mark on IMAGE-LEFT (not user's left on an unmirrored photo).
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

// Fake vision following photo-edge prompt: mark on image-left → left_cheek.
const visionImageLeftCheek = `{"zone_observations":[{"zone":"left_cheek","cue":"một điểm đỏ nhỏ trên má bên trái ảnh","severity":"mild"}]}`

func TestCheekZone_WebNoMetaMapsToUserRight(t *testing.T) {
	t.Parallel()
	labels := map[string]any{}
	ApplyCheckInDetail(labels, nil, visionImageLeftCheek, nil, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	assertStoredCheek(t, labels, "right_cheek")
}

func TestCheekZone_MirroredTrueMapsToUserLeft(t *testing.T) {
	t.Parallel()
	mirrored := true
	photo := photoContextJSON(t, []dto.PhotoMetaImage{{
		Index: 0, Kind: dto.PhotoKindFullFace, Camera: "front", Mirrored: &mirrored,
	}}, nil)
	labels := map[string]any{}
	ApplyCheckInDetail(labels, nil, visionImageLeftCheek, photo, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	assertStoredCheek(t, labels, "left_cheek")
}

func TestCheekZone_CloseupKeepsUserPickedZone(t *testing.T) {
	t.Parallel()
	photo := photoContextJSON(t, []dto.PhotoMetaImage{{
		Index: 0, Kind: dto.PhotoKindCloseup, Zone: "left_cheek",
	}}, nil)
	labels := map[string]any{}
	ApplyCheckInDetail(labels, nil, visionImageLeftCheek, photo, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientWeb, "vi")
	assertStoredCheek(t, labels, "left_cheek")
}

func TestCheekZone_AndroidUnmirroredSameMappingAsWeb(t *testing.T) {
	t.Parallel()
	// Main skipped vision remap for Android at save; we apply the same ShouldSwapCheeks
	// mapping when photo_meta does not set mirrored=true (typical).
	photo := photoContextJSON(t, []dto.PhotoMetaImage{{
		Index: 0, Kind: dto.PhotoKindFullFace, Camera: "front",
	}}, nil)
	parsed := &CoachStructuredOutput{ZoneNotesRaw: mustRawJSON(t, []map[string]string{{
		"zone": "right_cheek", "note": "Má phải của bạn có một điểm đỏ nhỏ.", "severity": "mild",
	}})}
	labels := map[string]any{}
	ApplyCheckInDetail(labels, parsed, visionImageLeftCheek, photo, CheckInPhotoEvidence{Kind: PhotoEvidenceOK}, domain.RefreshClientAndroid, "vi")
	notes, _ := labels["zone_notes"].([]dto.CoachZoneNote)
	if len(notes) != 1 || notes[0].Zone != "right_cheek" {
		t.Fatalf("android coach zone %#v", notes)
	}
	stored, _ := labels["vision_zone_observations"].([]visionZone)
	if len(stored) != 1 || stored[0].Zone != "right_cheek" {
		t.Fatalf("android vision stored %#v", stored)
	}
}

func TestCheekZone_CoachSeesMappedVisionOnce(t *testing.T) {
	t.Parallel()
	msg := buildSkinCheckCoachUserMessage(nil, nil, "", visionImageLeftCheek, "ok", "USER", CheckInCoachFacts{})
	if strings.Contains(msg, visionImageLeftCheek) || strings.Contains(msg, `"zone":"left_cheek"`) {
		t.Fatal("coach message must not contain image-edge left_cheek")
	}
	if !strings.Contains(msg, `"zone":"right_cheek"`) {
		t.Fatalf("coach should see user-side right_cheek; snippet: %.240s", msg)
	}
}

func TestCheekZone_NoDoubleFlipOnCoachGuard(t *testing.T) {
	t.Parallel()
	mapped := VisionJSONForCoach(visionImageLeftCheek, nil)
	check := &domain.SkinCheck{}
	out := &CoachStructuredOutput{ZoneNotesRaw: json.RawMessage(`[{"zone":"right_cheek","note":"Má phải đỏ","severity":"mild"}]`)}
	qa := webQAForCheck(check, CheckInCoachFacts{}, "ok", mapped, out)
	if qa.SwapCheeks {
		t.Fatal("design (a): guard must not swap after vision was mapped for coach")
	}
	sanitizeWebCoachOutput(out, qa)
	raw := string(out.ZoneNotesRaw)
	if !strings.Contains(raw, `"zone":"right_cheek"`) || strings.Contains(raw, "left_cheek") {
		t.Fatalf("double flip? %s", raw)
	}
}

func TestCheekZone_ArtifactsAndGeometry(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "" {
		t.Skip("local artifact PNGs")
	}
	artifactsDir := "/opt/cursor/artifacts"
	_ = os.MkdirAll(artifactsDir, 0o755)
	writeSyntheticCheekTestPNG(t, filepath.Join(artifactsDir, "cheek-a2-input.png"))
	writeCheekResultComposite(t, filepath.Join(artifactsDir, "cheek-a2-result.png"))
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

func writeCheekResultComposite(t *testing.T, path string) {
	t.Helper()
	cases := []struct {
		label string
		zone  string
		color color.RGBA
	}{
		{"web no meta (unmirrored): stored right_cheek = má phải", "right_cheek", color.RGBA{200, 60, 60, 255}},
		{"mirrored=true: stored left_cheek = má trái", "left_cheek", color.RGBA{60, 140, 60, 255}},
		{"close-up left_cheek picked: stored left_cheek", "left_cheek", color.RGBA{60, 90, 200, 255}},
	}
	const w, rowH = 640, 120
	img := image.NewRGBA(image.Rect(0, 0, w, rowH*len(cases)+40))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{248, 248, 248, 255}}, image.Point{}, draw.Src)
	for i, c := range cases {
		y0 := 20 + i*rowH
		for y := y0; y < y0+rowH-10; y++ {
			for x := 10; x < w-10; x++ {
				img.Set(x, y, c.color)
			}
		}
		drawMarkStripe(img, 30, y0+20, c.zone == "right_cheek")
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_ = png.Encode(f, img)
	// Human-readable captions live in the PR report; PNG uses color bands per case.
	_ = cases
}

func drawMarkStripe(img *image.RGBA, x0, y0 int, imageLeftMark bool) {
	markX := x0 + 80
	if !imageLeftMark {
		markX = x0 + 200
	}
	for y := y0; y < y0+30; y++ {
		for x := markX; x < markX+15; x++ {
			img.Set(x, y, color.RGBA{255, 30, 30, 255})
		}
	}
}