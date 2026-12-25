package wardrobe

import (
	"errors"
	"strings"
	"testing"

	"github.com/dadiary/backend/internal/domain"
)

func TestApplyShelfFields_ErrorsNameTheField(t *testing.T) {
	months := 61
	bad := "soon"
	cases := []struct {
		field string
		err   error
	}{
		{"pao_months", applyShelfFields(&domain.SkincareProduct{}, &months, nil, nil, nil)},
		{"expires_at", applyShelfFields(&domain.SkincareProduct{}, nil, &bad, nil, nil)},
		{"usage_time", applyShelfFields(&domain.SkincareProduct{}, nil, nil, &bad, nil)},
	}
	for _, tc := range cases {
		if !errors.Is(tc.err, ErrInvalidInput) || !strings.Contains(tc.err.Error(), tc.field) {
			t.Fatalf("%s: %v", tc.field, tc.err)
		}
	}
}
