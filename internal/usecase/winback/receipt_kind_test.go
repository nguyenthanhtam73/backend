package winback

import "testing"

func TestReceiptKind_FitsEngagementEventColumn(t *testing.T) {
	t.Parallel()
	for _, step := range []Step{StepD1, StepD3, StepD7} {
		k := ReceiptKind(step)
		if len(k) > 8 {
			t.Fatalf("step %d kind %q len=%d exceeds VARCHAR(8)", step, k, len(k))
		}
	}
}
