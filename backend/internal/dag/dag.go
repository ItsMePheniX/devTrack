// Package dag analyses a project's task dependency graph in memory.
//
// Writes are guarded elsewhere (a recursive SQL query rejects edges that
// would close a cycle). This package answers read questions for the whole
// graph in O(V+E): a valid work order, which tasks can start now, and how
// tasks group into "waves" that can run in parallel.
package dag

import (
	"errors"
	"slices"
)

// Edge says Blocker must be finished before Blocked can start.
type Edge struct {
	Blocker string
	Blocked string
}

// Analysis is the result of Analyze.
type Analysis struct {
	// Order is a topological order: every task appears after all of its
	// blockers. Ties keep the order the nodes were given in, so the output
	// is deterministic.
	Order []string
	// Level is the length of the longest blocker chain ending at a task.
	// Tasks with the same level don't depend on each other, so each level
	// is a wave of work that could run in parallel.
	Level map[string]int
	// Blockers lists the direct blockers of each task.
	Blockers map[string][]string
}

// ErrCycle means the edges don't form a DAG. It should never happen for
// data written through the API, so callers treat it as an internal error.
var ErrCycle = errors.New("dependency graph contains a cycle")

// Analyze runs Kahn's algorithm over nodes and edges. Edges that mention an
// unknown node are ignored.
func Analyze(nodes []string, edges []Edge) (*Analysis, error) {
	index := make(map[string]int, len(nodes))
	for i, n := range nodes {
		index[n] = i
	}

	indegree := make([]int, len(nodes))
	next := make([][]int, len(nodes))
	blockers := make(map[string][]string, len(nodes))
	for _, e := range edges {
		from, ok1 := index[e.Blocker]
		to, ok2 := index[e.Blocked]
		if !ok1 || !ok2 {
			continue
		}
		next[from] = append(next[from], to)
		indegree[to]++
		blockers[e.Blocked] = append(blockers[e.Blocked], e.Blocker)
	}

	// The "ready" set is kept sorted by original index so ties are stable.
	var ready []int
	for i := range nodes {
		if indegree[i] == 0 {
			ready = append(ready, i)
		}
	}

	level := make([]int, len(nodes))
	order := make([]string, 0, len(nodes))
	for len(ready) > 0 {
		cur := ready[0]
		ready = ready[1:]
		order = append(order, nodes[cur])
		for _, nb := range next[cur] {
			level[nb] = max(level[nb], level[cur]+1)
			indegree[nb]--
			if indegree[nb] == 0 {
				pos, _ := slices.BinarySearch(ready, nb)
				ready = slices.Insert(ready, pos, nb)
			}
		}
	}
	if len(order) != len(nodes) {
		return nil, ErrCycle
	}

	levels := make(map[string]int, len(nodes))
	for i, n := range nodes {
		levels[n] = level[i]
	}
	return &Analysis{Order: order, Level: levels, Blockers: blockers}, nil
}

// Ready returns the tasks, in topological order, that are not done and whose
// blockers are all done. done reports whether a task is finished.
func (a *Analysis) Ready(done func(string) bool) []string {
	var out []string
	for _, n := range a.Order {
		if done(n) {
			continue
		}
		ok := true
		for _, b := range a.Blockers[n] {
			if !done(b) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, n)
		}
	}
	return out
}
