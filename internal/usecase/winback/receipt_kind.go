package winback

import "fmt"

// Email send receipt kinds for win-back (must fit email_engagement_events.kind VARCHAR(8)).
const (
	ReceiptKindD1 = "wb_d1"
	ReceiptKindD3 = "wb_d3"
	ReceiptKindD7 = "wb_d7"
)

// ReceiptKind maps a win-back step to its email_send_receipts kind.
func ReceiptKind(step Step) string {
	switch step {
	case StepD1:
		return ReceiptKindD1
	case StepD3:
		return ReceiptKindD3
	case StepD7:
		return ReceiptKindD7
	default:
		return fmt.Sprintf("wb_d%d", step)
	}
}
