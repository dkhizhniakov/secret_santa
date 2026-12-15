//go:build !race

package handlers

import "time"

const slowFactor = time.Duration(1)
const heavyInfeasibleN = 150
