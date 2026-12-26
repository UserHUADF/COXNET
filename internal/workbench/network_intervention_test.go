package workbench

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestEdgeInterventionPath(t *testing.T) {
	names := []string{"private-a", "b", "c", "d"}
	edges := []networkEdge{{0, 1, 9}, {1, 2, 1}, {2, 3, 4}}
	original := slices.Clone(edges)
	points, text, err := runEdgeIntervention(t.Context(), names, edges, false, true, 3)
	if err != nil || len(points) != 4 || !slices.Equal(original, edges) || strings.Contains(text, "private") {
		t.Fatalf("invalid path experiment: %+v %s %v", points, text, err)
	}
	for k, want := range []float64{1, .5, .5, .25} {
		if points[k].K != k || points[k].Degree != want || points[k].Weight != []float64{1, .75, .5, .25}[k] {
			t.Errorf("path at budget %d: %+v", k, points[k])
		}
	}
	// The first deletion either cuts the middle edge (LCC 2/4) or a leaf edge (3/4).
	p := (.75 - points[1].Random) / .25
	wantSD := .25 * math.Sqrt(p*(1-p)*100/99)
	if p <= 0 || p >= 1 || math.Abs(points[1].RandomSD-wantSD) > 1e-12 || points[2].Random != .5 || points[2].RandomSD != 0 {
		t.Errorf("incorrect random baseline: %+v", points)
	}
	again, replay, err := runEdgeIntervention(t.Context(), []string{"d", "c", "b", "private-a"},
		[]networkEdge{{0, 1, 4}, {1, 2, 1}, {2, 3, 9}}, false, true, 3)
	if err != nil || !slices.Equal(points, again) || replay != text {
		t.Fatalf("edge order or orientation changed results: %v %+v", err, again)
	}
}

func TestEdgeInterventionReciprocalArcs(t *testing.T) {
	// b→a and b→c tie on out-degree × in-degree. b→a goes first, leaving a→b.
	points, text, err := runEdgeIntervention(t.Context(), []string{"c", "b", "a", "isolated"},
		[]networkEdge{{1, 0, 9}, {2, 1, 2}, {1, 2, 1}}, true, true, 3)
	if err != nil || len(points) != 4 || !strings.Contains(text, "弱连通") {
		t.Fatalf("directed experiment: %v %s", err, text)
	}
	for k, want := range []float64{.75, .75, .5, .25} {
		if points[k].Degree != want || points[k].Weight != []float64{.75, .5, .5, .25}[k] {
			t.Errorf("arc removal at budget %d: %+v", k, points[k])
		}
	}
}

func TestEdgeInterventionBudgets(t *testing.T) {
	var names []string
	var edges []networkEdge
	for i := range 21 {
		names = append(names, fmt.Sprint(i))
		edges = append(edges, networkEdge{i, (i + 1) % 21, 1})
	}
	for _, test := range []struct{ budget, count, end int }{{0, 3, 2}, {1, 2, 1}, {21, 11, 21}} {
		points, _, err := runEdgeIntervention(t.Context(), names, edges, false, false, test.budget)
		if err != nil || len(points) != test.count || points[0].K != 0 || points[test.count-1].K != test.end {
			t.Fatalf("budget %d: %v %+v", test.budget, err, points)
		}
		for i := 1; i < len(points); i++ {
			if points[i].K <= points[i-1].K || points[i].Weight != 0 || points[i].Degree > points[i-1].Degree {
				t.Fatalf("invalid curve: %+v", points)
			}
		}
	}
	for _, k := range []int{-1, 22} {
		if _, _, err := runEdgeIntervention(t.Context(), names, edges, false, false, k); err == nil {
			t.Errorf("accepted budget %d", k)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := runEdgeIntervention(ctx, names, edges, false, false, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	points, text, err := runEdgeIntervention(t.Context(), make([]string, 20_001), edges, false, false, 1)
	if err != nil || len(points) != 0 || !strings.Contains(text, "跳过") {
		t.Fatalf("size limit: %v %s", err, text)
	}
}

func BenchmarkEdgeInterventionLimit(b *testing.B) {
	const n = 20_000
	names := make([]string, n)
	var edges []networkEdge
	for i := range n {
		names[i] = fmt.Sprint(i)
		for j := 1; j <= 5; j++ {
			edges = append(edges, networkEdge{i, (i + j) % n, float64(j)})
		}
	}
	b.ResetTimer()
	for b.Loop() {
		curve, _, err := runEdgeIntervention(b.Context(), names, edges, false, true, len(edges))
		if err != nil || len(curve) != 11 || curve[0].Degree != 1 || curve[10].Weight != 1.0/n {
			b.Fatalf("limit experiment: %+v %v", curve, err)
		}
	}
}
