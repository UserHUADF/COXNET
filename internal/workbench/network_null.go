package workbench

import (
	"context"
	"fmt"
	"maps"
	"math"
	"math/rand"
	"slices"
	"strings"
)

func undirectedPair(u, v int) [2]int {
	return [2]int{min(u, v), max(u, v)}
}

// Use a fixed number of proposals, counting rejections as self-transitions.
// Stopping at a fixed number of accepted swaps would favor easily rewired graphs.
func rewireNetwork(ctx context.Context, edges [][2]int, links map[[2]int]bool, rng *rand.Rand, proposals int) (int, error) {
	swaps := 0
	for step := range proposals {
		if step%4096 == 0 && ctx.Err() != nil {
			return swaps, ctx.Err()
		}
		i, j := rng.Intn(len(edges)), rng.Intn(len(edges))
		left, right := edges[i], edges[j]
		a, b, c, d := left[0], left[1], right[0], right[1]
		if a == c || a == d || b == c || b == d {
			continue
		}
		if rng.Intn(2) == 1 {
			c, d = d, c
		}
		x, y := undirectedPair(a, c), undirectedPair(b, d)
		if links[x] || links[y] {
			continue
		}
		delete(links, left)
		delete(links, right)
		edges[i], edges[j] = x, y
		links[x], links[y] = true, true
		swaps++
	}
	return swaps, nil
}

func runNetworkNull(ctx context.Context, names []string, edges []networkEdge) (networkNullResult, string, error) {
	if err := ctx.Err(); err != nil {
		return networkNullResult{}, "", err
	}
	const seed, runs = 2027, 100
	var result networkNullResult
	var report strings.Builder
	report.WriteString("## 全局传递性与度保持零模型\n\n静态无向简单投影，去自环、合并反向弧与重边，忽略权重和时间。")
	skip := func(reason string) (networkNullResult, string, error) {
		result.Reason = reason
		return result, report.String() + reason + "本轮不报告 z 或 p 值。\n", ctx.Err()
	}
	if len(names) > 20_000 || len(edges) > 100_000 {
		return skip("超过 2 万个节点或 10 万条有效边，已跳过零模型。")
	}
	var original [][2]int
	links := make(map[[2]int]bool, len(edges))
	degrees := make([]int, len(names))
	for _, e := range orderedNetworkEdges(names, edges, false) {
		key := [2]int{e.U, e.V}
		if e.U == e.V || links[key] {
			continue
		}
		original = append(original, key)
		links[key] = true
		degrees[e.U]++
		degrees[e.V]++
	}
	m := len(original)
	var wedges int64
	for _, d := range degrees {
		wedges += int64(d) * int64(d-1) / 2
	}
	fmt.Fprintf(&report, "投影边数 E = %d，连通三元组 %d。全局传递性为闭合三元组数 / 连通三元组数。\n\n", m, wedges)
	if wedges == 0 {
		return skip("无连通三元组，全局传递性无定义。")
	}
	proposals := max(1000, 20*m)
	const maxWork = 75_000_000
	if runs*int64(proposals)+(runs+1)*wedges > maxWork {
		return skip("预计交换提议和三元组检查总量超过 7500 万次，已跳过零模型。")
	}
	neighbors := make([][]int, len(names))
	for i, d := range degrees {
		neighbors[i] = make([]int, 0, d)
	}
	// Degrees and hence the number of connected triples never change.
	transitivity := func(pairs [][2]int, present map[[2]int]bool) float64 {
		for i := range neighbors {
			neighbors[i] = neighbors[i][:0]
		}
		for _, e := range pairs {
			u, v := e[0], e[1]
			neighbors[u] = append(neighbors[u], v)
			neighbors[v] = append(neighbors[v], u)
		}
		closed := 0
		for _, adjacent := range neighbors {
			for i, u := range adjacent {
				for _, v := range adjacent[:i] {
					if present[undirectedPair(u, v)] {
						closed++
					}
				}
			}
		}
		return float64(closed) / float64(wedges)
	}
	result.Observed = transitivity(original, links)
	result.Proposals = proposals
	fmt.Fprintf(&report, "观测值 %.6f。Go math/rand 种子 %d，按端点标识对升序排列原图边。%d 条链分别从原图开始，每条链固定提出 max(1000, 20E) = %d 次双边交换。每次独立均匀抽两条边，从两种交叉配对中等概率选一种。端点不互异或产生重边时原地等待。保留各节点的度，不约束连通性。\n\n", result.Observed, seed, runs, proposals)
	rng := rand.New(rand.NewSource(seed))
	samples := make([]float64, runs)
	upper, shortChains := 0, 0
	var m2 float64
	for i := range samples {
		pairs, present := slices.Clone(original), maps.Clone(links)
		swaps, err := rewireNetwork(ctx, pairs, present, rng, proposals)
		if err != nil {
			return networkNullResult{}, "", err
		}
		result.Swaps += swaps
		if swaps < 10*m {
			shortChains++
		}
		x := transitivity(pairs, present)
		samples[i] = x
		if x >= result.Observed {
			upper++
		}
		diff := x - result.Mean
		result.Mean += diff / float64(i+1)
		m2 += diff * (x - result.Mean)
	}
	fmt.Fprintf(&report, "共接受 %d / %d 次交换，其中 %d 条链的有效交换少于 10E。有限步重连不能保证充分混合，结果只用于评估投影图相对于给定度序列的结构差异。\n\n", result.Swaps, proposals*runs, shortChains)
	if result.Swaps == 0 {
		return skip("未发生有效交换，图可能不可交换或提议次数不足。")
	}
	result.Samples = samples
	result.SD = math.Sqrt(m2 / (runs - 1))
	fmt.Fprintf(&report, "| 统计量 | 观测值 | 零模型均值 | 样本标准差 | 样本数 |\n| --- | ---: | ---: | ---: | ---: |\n| 全局传递性 | %.6f | %.6f | %.6f | %d |\n\n", result.Observed, result.Mean, result.SD, runs)
	if result.SD == 0 {
		return skip("零模型样本呈零方差，无法标准化。")
	}
	z := (result.Observed - result.Mean) / result.SD
	p := float64(upper+1) / (runs + 1)
	result.Z, result.P = &z, &p
	fmt.Fprintf(&report, "z = (观测值 − 零模型均值) / 样本标准差 = %.6f。经验上尾 p = (1 + 样本值不低于观测值的次数) / (1 + 样本数) = (1 + %d) / %d = %.6f。该检验不评价删边策略的显著性。\n", z, upper, runs+1, p)
	return result, report.String(), ctx.Err()
}
