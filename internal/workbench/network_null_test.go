package workbench

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestNetworkNullTwoTriangles(t *testing.T) {
	// A simple 2-regular graph on six vertices is a 6-cycle or two triangles.
	names := []string{"private-a", "b", "c", "d", "e", "f"}
	edges := []networkEdge{{0, 1, 4}, {1, 2, 3}, {2, 0, 1}, {3, 4, 1}, {4, 5, 1}, {5, 3, 1}}
	result, text, err := runNetworkNull(t.Context(), names, edges)
	if err != nil || result.Reason != "" || result.Swaps == 0 || result.Observed != 1 || len(result.Samples) != 100 ||
		result.Z == nil || result.P == nil || strings.Contains(text, "private") {
		t.Fatalf("null model: %v %+v %s", err, result, text)
	}
	closed := 0
	for _, sample := range result.Samples {
		if sample == 1 {
			closed++
		} else if sample != 0 {
			t.Fatalf("impossible 2-regular sample: %g", sample)
		}
	}
	mean := float64(closed) / 100
	sd := math.Sqrt(mean * (1 - mean) * 100 / 99)
	if math.Abs(result.Mean-mean) > 1e-12 || math.Abs(result.SD-sd) > 1e-12 ||
		math.Abs(*result.Z-(1-mean)/sd) > 1e-12 || *result.P != float64(closed+1)/101 {
		t.Fatalf("wrong statistics for %d closed samples: %+v", closed, result)
	}
	// Reverse the indexing and add a reciprocal arc. The unweighted projection is unchanged.
	slices.Reverse(names)
	for i, e := range edges {
		edges[i] = networkEdge{5 - e.V, 5 - e.U, 2}
	}
	again, report, err := runNetworkNull(t.Context(), names, append(edges, networkEdge{5, 4, 3}))
	if err != nil || !reflect.DeepEqual(result, again) || report != text {
		t.Fatalf("projection changed across representations: %+v %v", again, err)
	}
}

func TestNetworkNullDegenerate(t *testing.T) {
	names := []string{"a", "b", "c", "d"}
	for _, tc := range []struct {
		reason string
		edges  []networkEdge
		count  int
	}{
		{"无连通三元组", []networkEdge{{0, 1, 1}, {2, 3, 1}}, 0},
		{"交换", []networkEdge{{0, 1, 1}, {0, 2, 1}, {0, 3, 1}}, 0},
		{"零方差", []networkEdge{{0, 1, 1}, {1, 2, 1}, {2, 3, 1}}, 100},
	} {
		r, text, err := runNetworkNull(t.Context(), names, tc.edges)
		if err != nil || !strings.Contains(r.Reason, tc.reason) || !strings.Contains(text, r.Reason) || r.Z != nil || r.P != nil || len(r.Samples) != tc.count {
			t.Errorf("expected %s: %v %+v %s", tc.reason, err, r, text)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := runNetworkNull(ctx, names, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
}

func TestNetworkNullSwapsPreserveDegrees(t *testing.T) {
	edges := [][2]int{{0, 1}, {1, 2}, {2, 3}, {3, 4}, {4, 5}, {0, 5}, {0, 2}, {2, 5}}
	links := make(map[[2]int]bool)
	for _, e := range edges {
		links[e] = true
	}
	swaps, err := rewireNetwork(t.Context(), edges, links, rand.New(rand.NewSource(7)), 200)
	if err != nil || swaps == 0 || len(links) != len(edges) {
		t.Fatalf("swaps=%d edges=%v err=%v", swaps, edges, err)
	}
	var d [6]int
	for _, edge := range edges {
		if edge[0] >= edge[1] || !links[edge] {
			t.Fatalf("loop, duplicate or missing edge: %v", edge)
		}
		delete(links, edge)
		d[edge[0]]++
		d[edge[1]]++
	}
	if d != [6]int{3, 2, 4, 2, 2, 3} {
		t.Fatalf("degree sequence changed: %v", d)
	}
}

func TestNetworkNullWorkLimit(t *testing.T) {
	names := make([]string, 1500)
	edges := []networkEdge{{1, 2, 1}}
	for i := range names {
		names[i] = fmt.Sprint(i)
		if i > 0 {
			edges = append(edges, networkEdge{0, i, 1})
		}
	}
	result, _, err := runNetworkNull(t.Context(), names, edges)
	if err != nil || !strings.Contains(result.Reason, "跳过") || len(result.Samples) != 0 || result.P != nil || result.Z != nil {
		t.Fatalf("large wedge count: %+v %v", result, err)
	}
}

func BenchmarkNetworkNullNearLimit(b *testing.B) {
	const n = 20_000
	names := make([]string, n)
	var edges []networkEdge
	for i := range n {
		names[i] = fmt.Sprint(i)
		edges = append(edges, networkEdge{i, (i + 1) % n, 1})
		if i < n/2 {
			edges = append(edges, networkEdge{i, i + n/2, 1})
		}
	}
	b.ResetTimer()
	for b.Loop() {
		result, _, err := runNetworkNull(b.Context(), names, edges)
		if err != nil || len(result.Samples) != 100 || result.Observed != 0 {
			b.Fatalf("near limit null model: %+v %v", result, err)
		}
	}
}
