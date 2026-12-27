//go:build race

package caro

import "time"

// The race detector slows the search several times over.
const trumMoveBudget = 800 * time.Millisecond
