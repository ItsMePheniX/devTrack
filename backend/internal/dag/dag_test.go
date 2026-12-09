package dag

import (
	"errors"
	"slices"
	"testing"
)

func TestAnalyzeOrderAndLevels(t *testing.T) {
	// design -> api -> ui, design -> db -> api, docs is independent.
	nodes := []string{"ui", "api", "db", "design", "docs"}
	edges := []Edge{{"design", "api"}, {"api", "ui"}, {"design", "db"}, {"db", "api"}}

	a, err := Analyze(nodes, edges)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"design", "db", "api", "ui", "docs"} // ties go to the lowest input index
	if !slices.Equal(a.Order, want) {
		t.Fatalf("Order = %v, want %v", a.Order, want)
	}
	for n, lvl := range map[string]int{"design": 0, "docs": 0, "db": 1, "api": 2, "ui": 3} {
		if a.Level[n] != lvl {
			t.Errorf("Level[%s] = %d, want %d", n, a.Level[n], lvl)
		}
	}

	done := map[string]bool{"design": true}
	ready := a.Ready(func(n string) bool { return done[n] })
	if !slices.Equal(ready, []string{"db", "docs"}) {
		t.Fatalf("Ready = %v", ready)
	}
}

func TestAnalyzeCycle(t *testing.T) {
	_, err := Analyze([]string{"a", "b", "c"}, []Edge{{"a", "b"}, {"b", "c"}, {"c", "a"}})
	if !errors.Is(err, ErrCycle) {
		t.Fatalf("err = %v, want ErrCycle", err)
	}
}

func TestAnalyzeIgnoresUnknownNodes(t *testing.T) {
	a, err := Analyze([]string{"a"}, []Edge{{"a", "ghost"}, {"ghost", "a"}})
	if err != nil || !slices.Equal(a.Order, []string{"a"}) {
		t.Fatalf("got %v, %v", a, err)
	}
}

func TestAnalyzeEmpty(t *testing.T) {
	a, err := Analyze(nil, nil)
	if err != nil || len(a.Order) != 0 {
		t.Fatalf("got %v, %v", a, err)
	}
}
