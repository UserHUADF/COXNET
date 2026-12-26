package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestNetworkProfileCleaningAndDirectedProjection(t *testing.T) {
	raw := []byte("\ufeff# comment\r\n\r\nsource_id,target_id,weight\r\n\"private,a\",b,42\nb,\"private,a\",99\nb,\"private,a\",15\nb,c,9\nd,d,7\n,b\nwrong\n")
	for _, tc := range []struct {
		directed bool
		want     []string
	}{
		{true, []string{"有向", "重边 1", "E = 3", "密度 0.250000", "平均入度与出度均为 0.750000"}},
		{false, []string{"无向", "重边 2", "E = 2", "密度 0.333333"}},
	} {
		profile, err := profileNetworkEdges(t.Context(), raw, tc.directed, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range append(tc.want, "表头 1", "数据行 7", "无效行 2", "自环 1", "额外列 5", "N = 4", "平均度 1.000000", "最大度 2", "连通分量 2", "最大连通片 3", "孤立节点 1", "0.750000") {
			if !strings.Contains(profile.card, s) {
				t.Errorf("missing %q in %s", s, profile.card)
			}
		}
		if strings.Contains(profile.card+profile.baseline, "private") {
			t.Fatal("node label exposed")
		}
	}
}

func TestNetworkProfileDelimitersAndReproducibleBaseline(t *testing.T) {
	var first string
	for _, raw := range []string{
		"% header\n源节点\t目标节点\t权重\nx\ta\t1\nx\tb\t1\nx\tc\t1\n",
		"from to\n  c   x\nb   x\na x",
		"x;a\nb;x\nx;c",
	} {
		profile, err := profileNetworkEdges(t.Context(), []byte(raw), false, true)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(profile.card, "N = 4") || !strings.Contains(profile.baseline, "| 初始度降序 | 1 | 1 | 0.250000 |") ||
			!strings.Contains(profile.baseline, "2026") || !strings.Contains(profile.baseline, "100 次") {
			t.Fatalf("unexpected star network: %s\n%s", profile.card, profile.baseline)
		}
		if first != "" && first != profile.baseline {
			t.Errorf("row order or input format changed baseline: %s vs %s", first, profile.baseline)
		}
		first = profile.baseline
	}
}

func TestNetworkProfileWaitsForBaselineConfirmation(t *testing.T) {
	raw := []byte("节点1,节点2\na,b\nb,c\nc,a\n")
	profile, err := profileNetworkEdges(t.Context(), raw, false, false)
	if err != nil || profile.baseline != "" || !strings.Contains(profile.card, "全局传递性 1.000000") {
		t.Fatalf("before confirmation: %v %s %s", err, profile.card, profile.baseline)
	}
	confirmed, err := profileNetworkEdges(t.Context(), raw, false, true)
	if err != nil || confirmed.card != profile.card || confirmed.baseline == "" {
		t.Fatalf("after confirmation: %v %s %s", err, confirmed.card, confirmed.baseline)
	}
	replay, err := profileNetworkEdges(t.Context(), raw, false, true)
	if err != nil || !reflect.DeepEqual(replay, confirmed) {
		t.Errorf("baseline replay: %v %+v", err, replay)
	}
}

func TestNetworkProfileInvalidInputCancellationAndSize(t *testing.T) {
	for _, raw := range []string{"", "# nothing\n", "src,dst\n", "from,to\na,\n,b", "\tB\textra", "x,x", "a,\xff", "b,c\x00"} {
		if _, err := profileNetworkEdges(t.Context(), []byte(raw), true, true); err == nil {
			t.Errorf("accepted invalid input %q", raw)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := profileNetworkEdges(ctx, []byte("1,2"), true, true); !errors.Is(err, context.Canceled) {
		t.Errorf("expected cancellation, got %v", err)
	}
	var raw bytes.Buffer
	for i := range 20_000 {
		fmt.Fprintf(&raw, "%d,%d\n", i, i+1)
	}
	profile, err := profileNetworkEdges(t.Context(), raw.Bytes(), false, true)
	if err != nil || profile.BaselineEligible || profile.edges != nil || profile.names != nil || !strings.Contains(profile.card, "N = 20001") || !strings.Contains(profile.baseline, "跳过") {
		t.Fatalf("large input: %s %s, %v", profile.card, profile.baseline, err)
	}
}

func TestNetworkProfileWeightedTemporal(t *testing.T) {
	raw := []byte("source,target,w,t\n\"private,a\",b,0.5,0\nb,\"private,a\",2,0\n\"private,a\",b,1.5,1\nb,c,4,1\nd,e,3,4\nf,f,2,100\n")
	opt := networkOptions{WeightColumn: 3, TimeColumn: 4, TimeBins: 4}
	for _, directed := range []bool{true, false} {
		p, err := profileNetworkWithOptions(t.Context(), raw, directed, opt, true)
		if err != nil {
			t.Fatal(err)
		}
		edges, firstWeight, firstWindowEdges := 3, 4.0, 1
		if directed {
			edges, firstWeight, firstWindowEdges = 4, 2, 2
		}
		if p.Edges != edges || len(p.edges) != edges || len(p.names) != 6 || p.edges[0].Weight != firstWeight ||
			p.Events != 5 || p.TotalWeight != 11 || p.MaxStrength != 8 || p.Duplicates != 5-edges {
			t.Fatalf("directed=%v, unexpected graph: %+v", directed, p)
		}
		want := []networkSnapshot{
			{Index: 1, Start: "0", End: "1", Events: 2, Nodes: 2, Edges: firstWindowEdges, Largest: 2, Weight: 2.5},
			{Index: 2, Start: "1", End: "2", Events: 2, Nodes: 3, Edges: 2, Largest: 3, Weight: 5.5, Retained: 1},
			{Index: 3, Start: "2", End: "3"},
			{Index: 4, Start: "3", End: "4", Events: 1, Nodes: 2, Edges: 1, Largest: 2, Weight: 3},
		}
		if !reflect.DeepEqual(p.Snapshots, want) {
			t.Fatalf("unexpected windows: %+v", p.Snapshots)
		}
		preview, err := profileNetworkWithOptions(t.Context(), raw, directed, opt, false)
		if err != nil || preview.names != nil || preview.edges != nil || preview.card != p.card || !reflect.DeepEqual(preview.networkSummary, p.networkSummary) {
			t.Fatalf("inconsistent preview: %v %+v", err, preview)
		}
		body, err := json.Marshal(p)
		if err != nil || strings.Contains(string(body)+p.card+p.baseline, "private") {
			t.Fatalf("exposed raw labels or invalid JSON: %v", err)
		}
		for _, term := range []string{"总权重", "最大节点强度", "左闭右开", "与上窗共有", "弱连通"} {
			if !strings.Contains(p.card, term) {
				t.Errorf("missing %s in %s", term, p.card)
			}
		}
	}
}

func TestNetworkProfileTimeDelimiters(t *testing.T) {
	for _, raw := range []string{
		"\"a,1\";b;2026-01-01\nb;\"a,1\";2026-01-01T08:00:00+08:00\nc;d;2026-01-07",
		"\"a a\" b 2026-01-01\nb  \"a a\" 2026-01-01\nc d 2026-01-07",
		"a\tb\t2026-01-01\r\nb\ta\t2026-01-01T00:00:00Z\r\nc\td\t2026-01-07",
	} {
		p, err := profileNetworkWithOptions(t.Context(), []byte(raw), false, networkOptions{TimeColumn: 3}, false)
		if err != nil || len(p.Snapshots) != 6 || p.TotalWeight != 2 || p.Events != 3 || p.Snapshots[0].Weight != 1 ||
			p.Snapshots[0].Events != 2 || p.Snapshots[0].End != "2026-01-02T00:00:00Z" || p.Snapshots[5].Events != 1 {
			t.Fatalf("input %q: %v %+v", raw, err, p)
		}
	}
	p, err := profileNetworkWithOptions(t.Context(), []byte("a b 10\nb c 10"), true, networkOptions{TimeColumn: 3}, false)
	if err != nil || len(p.Snapshots) != 1 || p.Snapshots[0].Events != 2 || p.Snapshots[0].Nodes != 3 {
		t.Fatalf("constant time input: %v %+v", err, p)
	}
}

func TestNetworkProfileInvalidColumns(t *testing.T) {
	for _, row := range []string{
		"x,y,0,1", "x,y,-1,1", "x,y,NaN,1", "x,y,+Inf,1", "x,y,,1", "x,y,1", "x,y,\"2,3",
		"x,y,2,NaN", "x,y,2,2026-01-02", "x,y,2,not-a-date", "x,y,2,1e9999999", "x,y,2,1e-9999999",
		"x,y,2,2026-01-01T00:00:00.1234567891Z", "x,y,2," + strings.Repeat("1", 129),
	} {
		raw := []byte("# comment\n\nsource,target,w,t\na,b,1,0\n" + row)
		_, err := profileNetworkWithOptions(t.Context(), raw, true, networkOptions{WeightColumn: 3, TimeColumn: 4}, false)
		if err == nil || !strings.Contains(err.Error(), "第 5 行") {
			t.Errorf("expected line 5 error for %q, got %v", row, err)
		}
	}
	if _, err := profileNetworkWithOptions(t.Context(), []byte("a,b,1e308\na,b,1e308"), true, networkOptions{WeightColumn: 3}, false); err == nil {
		t.Error("accepted overflowing weights")
	}
}

func TestNetworkProfileExactTimeBoundaries(t *testing.T) {
	for _, tc := range []struct{ start, middle, end string }{
		{"1700000000000000000", "1700000000000000001", "1700000000000000002"},
		{"0.1", "0.3", "0.5"},
		{"0.10000000000000000001", "0.10000000000000000002", "0.10000000000000000003"},
		{"2024-01-01T00:00:00Z", "2025-01-01T00:00:00.000000001Z", "2026-01-02T00:00:00.000000002Z"},
	} {
		raw := []byte("a b " + tc.end + "\na c " + tc.middle + "\nb d " + tc.start)
		p, err := profileNetworkWithOptions(t.Context(), raw, false, networkOptions{TimeColumn: 3, TimeBins: 2}, false)
		if err != nil || len(p.Snapshots) != 2 || p.Snapshots[0].Events != 1 || p.Snapshots[1].Events != 2 ||
			p.Snapshots[0].Start != tc.start || p.Snapshots[1].Start != tc.middle || p.Snapshots[1].End != tc.end {
			t.Errorf("incorrect time boundary for %+v: %v %+v", tc, err, p.Snapshots)
		}
	}
}

func BenchmarkNetworkProfileTemporal(b *testing.B) {
	var data bytes.Buffer
	for i := range 300_000 {
		fmt.Fprintf(&data, "%d,%d,%d\n", i%1000, i%1000+1, i)
	}
	b.ReportAllocs()
	for b.Loop() {
		p, err := profileNetworkWithOptions(b.Context(), data.Bytes(), false, networkOptions{TimeColumn: 3, TimeBins: 24}, false)
		if err != nil || p.Events != 300_000 || len(p.Snapshots) != 24 || p.Snapshots[0].Events != 12_500 {
			b.Fatalf("large table: %v %d events", err, p.Events)
		}
	}
}
