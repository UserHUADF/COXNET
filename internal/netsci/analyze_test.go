package netsci_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"research-agent/internal/netsci"
)

func TestNetworkAnalysisPublicBoundary(t *testing.T) {
	raw := []byte("source,target,w,t\nprivate-node,b,2,0\nb,private-node,1,0\nb,c,6,2\nc,d,2,4\n")
	opt := netsci.Options{WeightColumn: 3, TimeColumn: 4, TimeBins: 2, EdgeBudget: 3}
	preview, err := netsci.Analyze(t.Context(), raw, false, opt, false)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Removal != nil || preview.Report != "" || !reflect.DeepEqual(preview.Null, netsci.NullResult{}) {
		t.Fatal("preview returned experimental results before confirmation")
	}
	full, err := netsci.Analyze(t.Context(), raw, false, opt, true)
	if err != nil {
		t.Fatal(err)
	}
	if full.Card != preview.Card || !reflect.DeepEqual(full.Profile, preview.Profile) {
		t.Fatal("preview and experiment used different inputs")
	}
	if len(full.Removal) != opt.Budget(full.Profile.Edges)+1 || full.Removal[1].Weight != .5 ||
		len(full.Null.Samples) != 100 || full.Null.Reason == "" || full.Null.P != nil || full.Null.Z != nil {
		t.Fatalf("unexpected path experiment: %+v", full)
	}
	data, err := json.Marshal(full)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data)+full.Card+full.Report, "private-node") ||
		bytes.Contains(data, []byte("Card")) || bytes.Contains(data, []byte("Report")) {
		t.Fatal("node labels or Markdown escaped into returned data")
	}
}

func TestNetworkAnalysisValidatesCleanedGraph(t *testing.T) {
	raw := []byte("a,b,1,0\nb,a,1,1\nb,c,3,2\nc,c,2,0")
	for _, opt := range []netsci.Options{
		{TimeColumn: 2}, {WeightColumn: 65}, {WeightColumn: 3, TimeColumn: 3},
		{TimeBins: 6}, {TimeColumn: 4, TimeBins: 1}, {TimeColumn: 4, TimeBins: 25},
		{EdgeBudget: -1}, {EdgeBudget: 3}, // Two unique undirected edges after cleaning.
	} {
		for _, run := range []bool{false, true} {
			got, err := netsci.Analyze(t.Context(), raw, false, opt, run)
			if err == nil || !reflect.DeepEqual(got, netsci.Result{}) {
				t.Fatalf("options %+v, run=%v: expected an error and no partial results, got %+v", opt, run, got)
			}
		}
	}
	directed, err := netsci.Analyze(t.Context(), raw, true, netsci.Options{EdgeBudget: 3}, false)
	if err != nil || directed.Profile.Edges != 3 {
		t.Fatalf("valid directed budget rejected: %v, %+v", err, directed.Profile)
	}
}

func TestNetworkAnalysisInputLimits(t *testing.T) {
	check := func(raw []byte, want string) {
		t.Helper()
		if _, err := netsci.Analyze(t.Context(), raw, false, netsci.Options{}, false); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("expected limit %q, got %v", want, err)
		}
	}
	check(bytes.Repeat([]byte{'x'}, 5<<20+1), "5 MiB")
	check(bytes.Repeat([]byte("a,b\n"), 300_001), "30 万条数据行")
	var raw []byte
	for i := 1; i <= 200_000; i++ {
		raw = append(raw, '0', ',')
		raw = strconv.AppendInt(raw, int64(i), 10)
		raw = append(raw, '\n')
	}
	check(raw, "20 万个节点")
}
