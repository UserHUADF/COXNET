package workbench

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type networkEvent struct {
	edge   int
	at     *big.Rat
	weight float64
}

type networkClock struct {
	numeric, dated bool
}

// Integer timestamps can be compared without allocating cross products.
func compareNetworkTime(a, b *big.Rat) int {
	if a.IsInt() && b.IsInt() {
		return a.Num().Cmp(b.Num())
	}
	return a.Cmp(b)
}

// Bound exponent and token lengths before allocating arbitrary-precision numbers.
var networkNumericTime = regexp.MustCompile(`^[+-]?(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[eE][+-]?[0-9]{1,3})?$`)
var networkSubnanosecond = regexp.MustCompile(`[.,][0-9]{10}`)

func (c *networkClock) parse(value string) (*big.Rat, error) {
	if len(value) > 128 {
		return nil, errors.New("时间字段超过 128 字节，请改用相对时间")
	}
	integer, intErr := strconv.ParseInt(value, 10, 64)
	if intErr == nil || networkNumericTime.MatchString(value) {
		if c.dated {
			return nil, errors.New("不能混用数值和日期时间")
		}
		c.numeric = true
		if intErr == nil {
			return big.NewRat(integer, 1), nil
		}
		x, ok := new(big.Rat).SetString(value)
		if !ok {
			return nil, errors.New("请输入有效的数值时间")
		}
		return x, nil
	}
	if networkSubnanosecond.MatchString(value) {
		return nil, errors.New("ISO 日期时间最多支持 9 位小数，请改用数值时间")
	}
	for _, layout := range []string{time.DateOnly, time.RFC3339Nano, "2006-01-02T15:04:05", time.DateTime, "2006-01-02T15:04Z07:00", "2006-01-02T15:04"} {
		t, err := time.Parse(layout, value)
		if err != nil {
			continue
		}
		if c.numeric {
			return nil, errors.New("不能混用数值和日期时间")
		}
		c.dated = true
		ns := new(big.Int).Mul(big.NewInt(t.Unix()), big.NewInt(1e9))
		ns.Add(ns, big.NewInt(int64(t.Nanosecond())))
		return new(big.Rat).SetInt(ns), nil
	}
	return nil, errors.New("请使用有限数值、ISO 日期或日期时间，例如 2026-01-01T08:00:00Z")
}

func networkTimeCeil(at *big.Rat) *big.Int {
	value, remainder := new(big.Int), new(big.Int)
	value.DivMod(at.Num(), at.Denom(), remainder)
	if remainder.Sign() != 0 {
		value.Add(value, big.NewInt(1))
	}
	return value
}

func (c networkClock) label(at *big.Rat) string {
	if c.numeric {
		if places, exact := at.FloatPrec(); exact {
			return at.FloatString(places)
		}
		return at.RatString()
	}
	seconds, ns := new(big.Int), new(big.Int)
	seconds.DivMod(networkTimeCeil(at), big.NewInt(1e9), ns)
	return time.Unix(seconds.Int64(), ns.Int64()).UTC().Format(time.RFC3339Nano)
}

func (c networkClock) snapshots(ctx context.Context, events []networkEvent, edges []networkEdge, opt networkOptions) ([]networkSnapshot, error) {
	lo, hi := events[0].at, events[0].at
	integers := true
	for _, ev := range events {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if compareNetworkTime(ev.at, lo) < 0 {
			lo = ev.at
		}
		if compareNetworkTime(ev.at, hi) > 0 {
			hi = ev.at
		}
		integers = integers && ev.at.IsInt()
	}
	n := opt.bins()
	if lo.Cmp(hi) == 0 {
		n = 1
	}
	bounds := make([]*big.Rat, n+1)
	bounds[0], bounds[n] = lo, hi
	span := new(big.Rat).Sub(hi, lo)
	for i := 1; i < n; i++ {
		step := new(big.Rat).Mul(span, big.NewRat(int64(i), int64(n)))
		bounds[i] = step.Add(step, lo)
	}
	labels := make([]string, len(bounds))
	for i, bound := range bounds {
		labels[i] = c.label(bound)
		// For integer events, t < boundary is equivalent to t < ceil(boundary).
		if integers && !bound.IsInt() {
			bounds[i] = new(big.Rat).SetInt(networkTimeCeil(bound))
		}
	}
	bins := make([][]int, n)
	for index, ev := range events {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		i := sort.Search(n-1, func(j int) bool { return compareNetworkTime(ev.at, bounds[j+1]) < 0 })
		bins[i] = append(bins[i], index)
	}

	out := make([]networkSnapshot, n)
	var previous map[int]bool
	for i, bin := range bins {
		s := networkSnapshot{Index: i + 1, Start: labels[i], End: labels[i+1], Events: len(bin)}
		seen := make(map[int]bool)
		// Only endpoints active in this window belong to its weak components.
		ids := make(map[int]int)
		var adj [][]int
		local := func(global int) int {
			if id, ok := ids[global]; ok {
				return id
			}
			id := len(adj)
			ids[global] = id
			adj = append(adj, nil)
			return id
		}
		for _, index := range bin {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			ev := events[index]
			if opt.WeightColumn != 0 || !seen[ev.edge] {
				s.Weight += ev.weight
			}
			if seen[ev.edge] {
				continue
			}
			seen[ev.edge] = true
			if previous[ev.edge] {
				s.Retained++
			}
			e := edges[ev.edge]
			u, v := local(e.U), local(e.V)
			adj[u] = append(adj[u], v)
			adj[v] = append(adj[v], u)
		}
		if math.IsInf(s.Weight, 0) {
			return nil, errors.New("时间窗内边权之和超出浮点数范围，请缩放权重")
		}
		s.Nodes, s.Edges = len(adj), len(seen)
		_, s.Largest = networkComponents(adj, nil)
		out[i], previous = s, seen
	}
	return out, nil
}

func (c networkClock) snapshotCard(windows []networkSnapshot, column int) string {
	var card strings.Builder
	fmt.Fprintf(&card, "\n## 时序快照\n\n时间取第 %d 列，范围 %s 至 %s。", column, windows[0].Start, windows[len(windows)-1].End)
	if c.dated {
		card.WriteString("未注明时区时按 UTC 处理。边界以 UTC 表示，非整纳秒向上取整显示。")
	} else {
		card.WriteString("数值时间沿用原始单位，无法用有限小数表示的边界以分数显示。")
	}
	if len(windows) == 1 {
		card.WriteString("所有有效事件时间相同，合并为单窗。")
	} else {
		fmt.Fprintf(&card, "在有效事件的时间范围内等宽分为 %d 窗，左闭右开，末窗包含终点，空窗保留。", len(windows))
	}
	card.WriteString("重复记录分别计为事件。每窗独立统计活跃端点、唯一边和边权之和，连通片按弱连通计算。共有边指相邻两窗均出现的唯一边，沿用静态图的方向规则。\n\n")
	card.WriteString("| 窗口 | 起点 | 终点 | 事件 | 活跃节点 | 唯一边 | 总权重 | 最大连通片节点数 | 与上窗共有边数 |\n| ---: | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |\n")
	for _, s := range windows {
		retained := "—"
		if s.Index > 1 {
			retained = strconv.Itoa(s.Retained)
		}
		fmt.Fprintf(&card, "| %d | %s | %s | %d | %d | %d | %g | %d | %s |\n", s.Index, s.Start, s.End, s.Events, s.Nodes, s.Edges, s.Weight, s.Largest, retained)
	}
	return card.String()
}
