//go:build race

package handlers

import "time"

// The race detector slows CPU-bound code by ~10-15x.
const slowFactor = time.Duration(15)
const heavyInfeasibleN = 60
