package workbench

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"
)

// Rank endpoints by label so ties and seeded samples are independent of file order.
func orderedNetworkEdges(names []string, edges []networkEdge, directed bool) []networkEdge {
	ids := make([]int, len(names))
	for i := range ids {
		ids[i] = i
	}
	slices.SortFunc(ids, func(a, b int) int { return strings.Compare(names[a], names[b]) })
	rank := make([]int, len(names))
	for i, id := range ids {
		rank[id] = i
	}
	ordered := slices.Clone(edges)
	for i, e := range ordered {
		u, v := rank[e.U], rank[e.V]
		if !directed && u > v {
			u, v = v, u
		}
		ordered[i].U, ordered[i].V = u, v
	}
	slices.SortFunc(ordered, func(a, b networkEdge) int {
		return cmp.Or(cmp.Compare(a.U, b.U), cmp.Compare(a.V, b.V))
	})
	return ordered
}

// Add deleted edges back in reverse order. Roots store negative component sizes.
// A reciprocal arc rejoins vertices already connected by its surviving counterpart.
func edgeRemovalCurve(parent []int, order []networkEdge, points []networkRemovalPoint) []float64 {
	for i := range parent {
		parent[i] = -1
	}
	root := func(v int) int {
		for parent[v] >= 0 {
			if parent[parent[v]] >= 0 {
				parent[v] = parent[parent[v]]
			}
			v = parent[v]
		}
		return v
	}
	curve := make([]float64, len(points))
	largest, next := 1, len(order)
	for i := len(points) - 1; i >= 0; i-- {
		for next > points[i].K {
			next--
			e := order[next]
			u, v := root(e.U), root(e.V)
			if u == v {
				continue
			}
			if parent[u] > parent[v] {
				u, v = v, u
			}
			parent[u] += parent[v]
			parent[v] = u
			largest = max(largest, -parent[u])
		}
		curve[i] = float64(largest) / float64(len(parent))
	}
	return curve
}

func networkBudget(k, m int) int {
	if k == 0 {
		return max(1, m/10)
	}
	return k
}

func runEdgeIntervention(ctx context.Context, names []string, edges []networkEdge, directed, weighted bool, budget int) ([]networkRemovalPoint, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	const heading = "## 同预算删边实验\n\n"
	n, m := len(names), len(edges)
	if budget < 0 || budget > m || m == 0 {
		return nil, "", networkInputError("删边预算须在 1 至有效边数之间，留空使用默认值。")
	}
	if n > 20_000 || m > 100_000 {
		return nil, heading + "超过 2 万个节点或 10 万条有效边，已跳过删边实验。\n", nil
	}
	budgetRule := "用户指定"
	if budget == 0 {
		budget = networkBudget(budget, m)
		budgetRule = "默认 max(1, ⌊E/10⌋)"
	}
	steps := min(10, budget)
	points := make([]networkRemovalPoint, steps+1)
	for i := range points {
		points[i].K = i * budget / steps
	}
	frame := orderedNetworkEdges(names, edges, directed)
	out, in := make([]int, n), make([]int, n)
	for _, e := range frame {
		out[e.U]++
		in[e.V]++
		if !directed {
			out[e.V]++
			in[e.U]++
		}
	}
	order := slices.Clone(frame)
	parent := make([]int, n)
	slices.SortStableFunc(order, func(a, b networkEdge) int {
		return cmp.Compare(out[b.U]*in[b.V], out[a.U]*in[a.V])
	})
	for i, y := range edgeRemovalCurve(parent, order, points) {
		points[i].Degree = y
	}
	if weighted {
		copy(order, frame)
		slices.SortStableFunc(order, func(a, b networkEdge) int { return cmp.Compare(b.Weight, a.Weight) })
		for i, y := range edgeRemovalCurve(parent, order, points) {
			points[i].Weight = y
		}
	}
	const seed, runs = 2026, 100
	rng := rand.New(rand.NewSource(seed))
	for run := 1; run <= runs; run++ {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		copy(order, frame)
		rng.Shuffle(m, func(i, j int) { order[i], order[j] = order[j], order[i] })
		for i, y := range edgeRemovalCurve(parent, order, points) {
			p := &points[i]
			diff := y - p.Random
			p.Random += diff / float64(run)
			p.RandomSD += diff * (y - p.Random)
		}
	}
	var report strings.Builder
	report.WriteString(heading)
	fmt.Fprintf(&report, "静态图 N = %d，E = %d。每删一条边计一单位成本，最大预算 K = %d（%s）。", n, m, budget, budgetRule)
	if directed {
		report.WriteString("反向弧分别删除，按源点出度 × 终点入度降序，按弱连通计算。")
	} else {
		report.WriteString("按两端节点的度积降序，端点按标识升序排列。")
	}
	if weighted {
		report.WriteString("另按边权降序删除，边权只影响排序。")
	}
	report.WriteString("各策略均按初始值排序，删除后不重算，并列按端点标识对的 UTF-8 字节序升序。\n\n")
	fmt.Fprintf(&report, "均匀随机对照以端点标识对升序为抽样框，Go math/rand 种子 %d，连续生成 %d 次无放回随机排列，每次各预算共用同一排列的前缀。表中为剩余最大连通片节点数 / 原始 N，保留全部节点。\n\n", seed, runs)
	if weighted {
		report.WriteString("| 删边数 | 初始度积 | 初始权重 | 随机均值 | 随机样本标准差 |\n| ---: | ---: | ---: | ---: | ---: |\n")
	} else {
		report.WriteString("| 删边数 | 初始度积 | 随机均值 | 随机样本标准差 |\n| ---: | ---: | ---: | ---: |\n")
	}
	for i := range points {
		p := &points[i]
		p.RandomSD = math.Sqrt(p.RandomSD / (runs - 1))
		fmt.Fprintf(&report, "| %d | %.6f |", p.K, p.Degree)
		if weighted {
			fmt.Fprintf(&report, " %.6f |", p.Weight)
		}
		fmt.Fprintf(&report, " %.6f | %.6f |\n", p.Random, p.RandomSD)
	}
	report.WriteString("\n仅衡量静态结构连通性，未模拟时序过程、传播或真实干预，也未检验策略间差异的显著性。\n")
	return points, report.String(), ctx.Err()
}
