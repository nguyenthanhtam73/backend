package ai

import "github.com/dadiary/backend/internal/dto"

// CheekSideKnown reports whether left/right cheek labels are reliable for this
// check-in. Unknown covers web check-ins with no photo_meta and front-camera
// uploads without an explicit mirrored flag.
func CheekSideKnown(doc dto.StoredPhotoContext) bool {
	if len(doc.Images) == 0 {
		return false
	}
	closeups, others := 0, 0
	for _, img := range doc.Images {
		if img.Kind == dto.PhotoKindCloseup && img.Zone != "" && img.Zone != "other" {
			closeups++
		} else {
			others++
		}
	}
	if closeups > 0 && others == 0 {
		return true
	}
	for _, img := range doc.Images {
		if img.Camera == "rear" {
			return true
		}
		if img.Mirrored != nil {
			return true
		}
	}
	return false
}