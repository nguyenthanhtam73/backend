package ai

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
)

var onboardingPhotoGateCounterMu sync.Mutex

type onboardingPhotoGateCounter struct {
	load atomic.Uint64
}

var onboardingPhotoGateCounters = map[string]*onboardingPhotoGateCounter{
	"pixel_overexposed": {},
	"pixel_color_cast":  {},
	"pixel_blocky":      {},
	"filter_beauty":     {},
	"makeup_clear":      {},
	"makeup_soft_tip":   {},
}

func recordOnboardingPhotoGateBlock(reason string) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return
	}
	c, ok := onboardingPhotoGateCounters[reason]
	if !ok {
		return
	}
	c.load.Add(1)
}

func onboardingPhotoGateCountsSinceBoot() string {
	onboardingPhotoGateCounterMu.Lock()
	defer onboardingPhotoGateCounterMu.Unlock()
	keys := []string{
		"pixel_overexposed", "pixel_color_cast", "pixel_blocky",
		"filter_beauty", "makeup_clear", "makeup_soft_tip",
	}
	var parts []string
	for _, k := range keys {
		n := onboardingPhotoGateCounters[k].load.Load()
		parts = append(parts, fmt.Sprintf("%s=%d", k, n))
	}
	return strings.Join(parts, ",")
}
