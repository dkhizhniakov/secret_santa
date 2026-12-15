package handlers

import (
	"math/rand/v2"
	"time"

	"github.com/google/uuid"
)

// backtrackBudget is the wall-clock budget of the randomized backtracking phase; the deadline is
// checked every deadlineCheckEvery search nodes. If it is exceeded, the (already computed,
// randomized) matching result is used.
const (
	backtrackBudget    = 300 * time.Millisecond
	deadlineCheckEvery = 1024
)

// derangementWithExclusions assigns each id a receiver such that nobody gets themselves
// or an excluded counterpart (exclusions are looked up as exclusions[giver][receiver]).
// It returns nil only when no valid assignment exists.
//
// Phase 1 runs a randomized augmenting-path perfect matching (polynomial, complete): if it
// fails no assignment exists and we return immediately. Phase 2 is a randomized backtracking
// search (shuffled giver order and candidates, most-constrained giver first) with a wall-clock
// deadline which yields well-mixed results; if the deadline is hit the matching is used.
func derangementWithExclusions(ids []uuid.UUID, exclusions map[uuid.UUID]map[uuid.UUID]bool) map[uuid.UUID]uuid.UUID {
	n := len(ids)
	if n < 2 {
		return nil
	}

	allowed := func(giver, receiver uuid.UUID) bool {
		return giver != receiver && !exclusions[giver][receiver]
	}

	// candidates[i] = indices of ids that giver i may give to, shuffled
	candidates := make([][]int, n)
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			if allowed(ids[i], ids[j]) {
				candidates[i] = append(candidates[i], j)
			}
		}
		if len(candidates[i]) == 0 {
			return nil
		}
		rand.Shuffle(len(candidates[i]), func(a, b int) {
			candidates[i][a], candidates[i][b] = candidates[i][b], candidates[i][a]
		})
	}

	fallback := augmentingMatch(n, candidates)
	if fallback == nil {
		return nil // provably impossible
	}
	if match := backtrack(n, candidates, time.Now().Add(backtrackBudget)); match != nil {
		return toMap(ids, match)
	}
	return toMap(ids, fallback)
}

func toMap(ids []uuid.UUID, match []int) map[uuid.UUID]uuid.UUID {
	res := make(map[uuid.UUID]uuid.UUID, len(ids))
	for i, j := range match {
		res[ids[i]] = ids[j]
	}
	return res
}

// backtrack returns match[giver] = receiver, or nil if none found before the deadline.
func backtrack(n int, candidates [][]int, deadline time.Time) []int {
	match := make([]int, n)
	for i := range match {
		match[i] = -1
	}
	used := make([]bool, n)
	assigned := make([]bool, n)
	nodes := 0
	expired := false

	var solve func(done int) bool
	solve = func(done int) bool {
		if done == n {
			return true
		}
		nodes++
		if nodes%deadlineCheckEvery == 0 && time.Now().After(deadline) {
			expired = true
		}
		if expired {
			return false
		}
		// Pick the unassigned giver with the fewest remaining free receivers (random tie-break via
		// the shuffled candidate order and a random starting offset).
		best, bestCount := -1, n+1
		start := rand.IntN(n)
		for k := 0; k < n; k++ {
			g := (start + k) % n
			if assigned[g] {
				continue
			}
			cnt := 0
			for _, r := range candidates[g] {
				if !used[r] {
					cnt++
				}
			}
			if cnt < bestCount {
				best, bestCount = g, cnt
			}
		}
		if bestCount == 0 {
			return false
		}
		assigned[best] = true
		for _, r := range candidates[best] {
			if used[r] {
				continue
			}
			used[r] = true
			match[best] = r
			if solve(done + 1) {
				return true
			}
			used[r] = false
			match[best] = -1
			if expired {
				break
			}
		}
		assigned[best] = false
		return false
	}

	if solve(0) {
		return match
	}
	return nil
}

// augmentingMatch is Kuhn's algorithm over randomly ordered givers; complete for bipartite matching.
func augmentingMatch(n int, candidates [][]int) []int {
	matchRecv := make([]int, n) // receiver -> giver
	for i := range matchRecv {
		matchRecv[i] = -1
	}
	order := rand.Perm(n)

	var try func(g int, seen []bool) bool
	try = func(g int, seen []bool) bool {
		for _, r := range candidates[g] {
			if seen[r] {
				continue
			}
			seen[r] = true
			if matchRecv[r] == -1 || try(matchRecv[r], seen) {
				matchRecv[r] = g
				return true
			}
		}
		return false
	}

	for _, g := range order {
		if !try(g, make([]bool, n)) {
			return nil
		}
	}
	match := make([]int, n)
	for r, g := range matchRecv {
		match[g] = r
	}
	return match
}
