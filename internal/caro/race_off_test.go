//go:build !race

package caro

import "time"

const trumMoveBudget = 80 * time.Millisecond
