package handlers

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/google/uuid"
)

type exMap = map[uuid.UUID]map[uuid.UUID]bool

func newIDs(n int) []uuid.UUID {
	ids := make([]uuid.UUID, n)
	for i := range ids {
		ids[i] = uuid.New()
	}
	return ids
}

// addExclusion adds a bidirectional exclusion, mirroring DrawNames.
func addExclusion(ex exMap, a, b uuid.UUID) {
	if ex[a] == nil {
		ex[a] = map[uuid.UUID]bool{}
	}
	if ex[b] == nil {
		ex[b] = map[uuid.UUID]bool{}
	}
	ex[a][b] = true
	ex[b][a] = true
}

func checkAssignment(t *testing.T, ids []uuid.UUID, ex exMap, res map[uuid.UUID]uuid.UUID) {
	t.Helper()
	if len(res) != len(ids) {
		t.Fatalf("expected %d givers, got %d", len(ids), len(res))
	}
	received := map[uuid.UUID]int{}
	for _, giver := range ids {
		recv, ok := res[giver]
		if !ok {
			t.Fatalf("giver %s has no assignment", giver)
		}
		if recv == giver {
			t.Fatalf("self assignment for %s", giver)
		}
		if ex[giver][recv] || ex[recv][giver] {
			t.Fatalf("excluded pair assigned: %s -> %s", giver, recv)
		}
		received[recv]++
	}
	for _, id := range ids {
		if received[id] != 1 {
			t.Fatalf("member %s receives %d times", id, received[id])
		}
	}
}

// bruteForceFeasible reports whether any valid derangement exists (n <= 8).
func bruteForceFeasible(ids []uuid.UUID, ex exMap) bool {
	n := len(ids)
	used := make([]bool, n)
	var rec func(i int) bool
	rec = func(i int) bool {
		if i == n {
			return true
		}
		for j := 0; j < n; j++ {
			if used[j] || i == j || ex[ids[i]][ids[j]] {
				continue
			}
			used[j] = true
			if rec(i + 1) {
				return true
			}
			used[j] = false
		}
		return false
	}
	return rec(0)
}

// oracleFeasible is an independent deterministic bipartite-matching check (Kuhn, fixed order).
func oracleFeasible(ids []uuid.UUID, ex exMap) bool {
	n := len(ids)
	matchR := make([]int, n)
	for i := range matchR {
		matchR[i] = -1
	}
	var try func(g int, seen []bool) bool
	try = func(g int, seen []bool) bool {
		for r := 0; r < n; r++ {
			if r == g || ex[ids[g]][ids[r]] || seen[r] {
				continue
			}
			seen[r] = true
			if matchR[r] < 0 || try(matchR[r], seen) {
				matchR[r] = g
				return true
			}
		}
		return false
	}
	for g := 0; g < n; g++ {
		if !try(g, make([]bool, n)) {
			return false
		}
	}
	return true
}

func TestDraw_TooFewMembers(t *testing.T) {
	if derangementWithExclusions(nil, nil) != nil {
		t.Fatal("nil input should be nil")
	}
	if derangementWithExclusions(newIDs(1), nil) != nil {
		t.Fatal("single member must be impossible")
	}
}

func TestDraw_TwoMembersSwap(t *testing.T) {
	ids := newIDs(2)
	res := derangementWithExclusions(ids, exMap{})
	if res == nil {
		t.Fatal("two members can swap")
	}
	checkAssignment(t, ids, exMap{}, res)
}

func TestDraw_NoExclusionsProperty(t *testing.T) {
	for n := 3; n <= 60; n++ {
		ids := newIDs(n)
		for rep := 0; rep < 5; rep++ {
			res := derangementWithExclusions(ids, exMap{})
			if res == nil {
				t.Fatalf("n=%d: no assignment without exclusions", n)
			}
			checkAssignment(t, ids, exMap{}, res)
		}
	}
}

func TestDraw_RandomExclusionsProperty(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	feasibleSeen, infeasibleSeen := 0, 0
	for iter := 0; iter < 1500; iter++ {
		n := 3 + rng.IntN(58) // 3..60
		ids := newIDs(n)
		ex := exMap{}
		density := rng.Float64() * 0.9
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				if rng.Float64() < density {
					addExclusion(ex, ids[i], ids[j])
				}
			}
		}
		res := derangementWithExclusions(ids, ex)
		want := oracleFeasible(ids, ex)
		if (res != nil) != want {
			t.Fatalf("iter %d n=%d density=%.2f: got feasible=%v, oracle=%v", iter, n, density, res != nil, want)
		}
		if res != nil {
			feasibleSeen++
			checkAssignment(t, ids, ex, res)
		} else {
			infeasibleSeen++
		}
	}
	if feasibleSeen < 100 || infeasibleSeen < 20 {
		t.Fatalf("poor coverage: feasible=%d infeasible=%d", feasibleSeen, infeasibleSeen)
	}
}

func TestDraw_MatchesBruteForceSmall(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 9))
	feasible, infeasible := 0, 0
	for iter := 0; iter < 3000; iter++ {
		n := 2 + rng.IntN(6) // 2..7
		ids := newIDs(n)
		ex := exMap{}
		p := rng.Float64()
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				if rng.Float64() < p {
					addExclusion(ex, ids[i], ids[j])
				}
			}
		}
		res := derangementWithExclusions(ids, ex)
		want := bruteForceFeasible(ids, ex)
		if (res != nil) != want {
			t.Fatalf("iter %d n=%d: impl feasible=%v brute=%v", iter, n, res != nil, want)
		}
		if res != nil {
			feasible++
			checkAssignment(t, ids, ex, res)
		} else {
			infeasible++
		}
	}
	if feasible == 0 || infeasible == 0 {
		t.Fatalf("need both outcomes, feasible=%d infeasible=%d", feasible, infeasible)
	}
}

// Hall-violation: three members who all exclude each other and nobody else... with n=3 and a
// full triangle excluded there is no assignment, even though every giver has candidates elsewhere.
func TestDraw_ImpossibleHallViolation(t *testing.T) {
	ids := newIDs(5)
	ex := exMap{}
	// ids[0], ids[1], ids[2] can only give to ids[3] or ids[4]; ids[3], ids[4]
	// can accept at most two receivers in total, so three givers cannot be served.
	for _, a := range ids[:3] {
		for _, b := range ids[:3] {
			if a != b {
				addExclusion(ex, a, b)
			}
		}
	}
	if res := derangementWithExclusions(ids, ex); res != nil {
		t.Fatalf("expected impossible, got %v", res)
	}
	if bruteForceFeasible(ids, ex) {
		t.Fatal("test precondition wrong: brute force says feasible")
	}
}

func TestDraw_GiverWithNoCandidates(t *testing.T) {
	ids := newIDs(4)
	ex := exMap{}
	for _, o := range ids[1:] {
		addExclusion(ex, ids[0], o)
	}
	if derangementWithExclusions(ids, ex) != nil {
		t.Fatal("expected nil when one member excludes everyone")
	}
}

// Forced unique solution: undirected cycle only allows the two cyclic directions.
func TestDraw_OnlyCycleAllowed(t *testing.T) {
	for _, n := range []int{3, 4, 5, 10, 31} {
		ids := newIDs(n)
		ex := exMap{}
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				adjacent := j == i+1 || (i == 0 && j == n-1)
				if !adjacent {
					addExclusion(ex, ids[i], ids[j])
				}
			}
		}
		res := derangementWithExclusions(ids, ex)
		if res == nil {
			t.Fatalf("n=%d cycle should be feasible", n)
		}
		checkAssignment(t, ids, ex, res)
	}
}

func TestDraw_HeavyExclusionsTerminatesQuickly(t *testing.T) {
	const n = 150
	rng := rand.New(rand.NewPCG(42, 43))
	for rep := 0; rep < 5; rep++ {
		ids := newIDs(n)
		perm := rng.Perm(n)
		allowed := map[[2]int]bool{}
		allow := func(a, b int) {
			if a > b {
				a, b = b, a
			}
			allowed[[2]int{a, b}] = true
		}
		// hidden Hamiltonian cycle guarantees feasibility
		for i := 0; i < n; i++ {
			allow(perm[i], perm[(i+1)%n])
		}
		// a few extra allowed edges
		for k := 0; k < n/3; k++ {
			a, b := rng.IntN(n), rng.IntN(n)
			if a != b {
				allow(a, b)
			}
		}
		ex := exMap{}
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				if !allowed[[2]int{i, j}] {
					addExclusion(ex, ids[i], ids[j])
				}
			}
		}
		start := time.Now()
		res := derangementWithExclusions(ids, ex)
		el := time.Since(start)
		if res == nil {
			t.Fatal("feasible instance reported impossible")
		}
		checkAssignment(t, ids, ex, res)
		if el > 2*time.Second*slowFactor {
			t.Fatalf("too slow: %v", el)
		}
	}
}

func TestDraw_HeavyInfeasibleTerminatesQuickly(t *testing.T) {
	n := heavyInfeasibleN
	ids := newIDs(n)
	ex := exMap{}
	// 80 members form a clique of mutual exclusions; remaining 70 cannot absorb them.
	for i := 0; i < n*8/15; i++ {
		for j := i + 1; j < n*8/15; j++ {
			addExclusion(ex, ids[i], ids[j])
		}
	}
	start := time.Now()
	res := derangementWithExclusions(ids, ex)
	el := time.Since(start)
	if res != nil {
		t.Fatal("expected infeasible")
	}
	if oracleFeasible(ids, ex) {
		t.Fatal("test precondition wrong")
	}
	// Infeasibility is proven by the polynomial matching before any backtracking starts.
	if el > 500*time.Millisecond*slowFactor {
		t.Fatalf("infeasible detection too slow: %v", el)
	}
}

// Results should be well mixed: not always the same assignment.
func TestDraw_Randomized(t *testing.T) {
	ids := newIDs(6)
	seen := map[uuid.UUID]map[uuid.UUID]bool{}
	for k := 0; k < 200; k++ {
		res := derangementWithExclusions(ids, exMap{})
		if res == nil {
			t.Fatal("nil")
		}
		for g, r := range res {
			if seen[g] == nil {
				seen[g] = map[uuid.UUID]bool{}
			}
			seen[g][r] = true
		}
	}
	for _, id := range ids {
		if len(seen[id]) < 4 { // 5 possible receivers
			t.Fatalf("giver %s only ever gave to %d distinct receivers; poor mixing", id, len(seen[id]))
		}
	}
}
