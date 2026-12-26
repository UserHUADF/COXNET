package workbench

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"math"
	"math/big"
	"math/rand"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

func networkEdgeHeader(a, b string) bool {
	normalize := func(s string) string {
		return strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), "id"), "_")
	}
	switch normalize(a) {
	case "source", "src", "from", "fromnode", "source_node", "node1", "u", "源", "节点1", "源节点", "起点", "起始节点", "发送者":
		switch normalize(b) {
		case "target", "dst", "dest", "destination", "to", "tonode", "target_node", "node2", "v", "目标", "节点2", "目标节点", "终点", "结束节点", "接收者":
			return true
		}
	}
	return false
}

// The preview exposes only aggregates. The two Markdown artifacts stay in the workflow.
type networkProfile struct {
	networkSummary
	Nodes            int  `json:"nodes"`
	Edges            int  `json:"edges"`
	Rows             int  `json:"rows"`
	Header           bool `json:"header"`
	Invalid          int  `json:"invalid"`
	Loops            int  `json:"loops"`
	Duplicates       int  `json:"duplicates"`
	Extra            int  `json:"extra"`
	Largest          int  `json:"largest"`
	BaselineEligible bool `json:"baselineEligible"`
	card, baseline   string
	edges            []networkEdge
	names            []string
}

func profileNetworkEdges(ctx context.Context, raw []byte, directed, withBaseline bool) (networkProfile, error) {
	return profileNetworkWithOptions(ctx, raw, directed, networkOptions{}, withBaseline)
}

// Infer the delimiter outside quoted fields, including headers with quoted labels.
func networkSeparator(line string) rune {
	quoted := false
	var sep rune
	for _, c := range line {
		if c == '"' {
			quoted = !quoted
		} else if !quoted {
			if c == '\t' {
				return c
			}
			if sep == 0 && (c == ',' || c == ';') {
				sep = c
			}
		}
	}
	return sep
}

func networkFields(line string, sep rune, limit int) ([]string, error) {
	if strings.Contains(line, `"`) {
		reader := csv.NewReader(strings.NewReader(line))
		reader.Comma = sep
		reader.TrimLeadingSpace = sep != '\t'
		if sep == 0 {
			reader.Comma = ' '
		}
		return reader.Read()
	}
	if sep != 0 {
		return strings.SplitN(line, string(sep), limit+1), nil
	}
	var fields []string
	for field := range strings.FieldsSeq(line) {
		fields = append(fields, field)
		if len(fields) == limit {
			break
		}
	}
	return fields, nil
}

func profileNetworkWithOptions(ctx context.Context, raw []byte, directed bool, opt networkOptions, withBaseline bool) (networkProfile, error) {
	if err := ctx.Err(); err != nil {
		return networkProfile{}, err
	}
	if err := opt.validate(); err != nil {
		return networkProfile{}, err
	}
	if len(raw) > 5<<20 || !utf8.Valid(raw) || slices.Contains(raw, byte(0)) {
		return networkProfile{}, errors.New("请使用不超过 5 MiB 的 UTF-8 边表文本")
	}
	ids := make(map[string]int)
	var names []string
	var adj [][]int
	node := func(name string) int {
		if id, ok := ids[name]; ok {
			return id
		}
		id := len(names)
		ids[name] = id
		names = append(names, name)
		adj = append(adj, nil)
		return id
	}
	// Store one-based edge IDs so an absent pair is distinct from the first edge.
	edges := make(map[[2]int]int)
	var list []networkEdge
	var summary networkSummary
	var clock networkClock
	var events []networkEvent
	if opt.TimeColumn != 0 {
		events = make([]networkEvent, 0, min(300_000, bytes.Count(raw, []byte{'\n'})+1))
	}
	var header, rows, invalid, extra, loops, duplicates, lineNo int
	var sep rune
	lastColumn := max(2, opt.WeightColumn, opt.TimeColumn)
	for line := range strings.SplitSeq(strings.TrimPrefix(string(raw), "\ufeff"), "\n") {
		lineNo++
		if err := ctx.Err(); err != nil {
			return networkProfile{}, err
		}
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") || strings.HasPrefix(trim, "%") {
			continue
		}
		first := header+rows == 0
		if first {
			sep = networkSeparator(line)
		}
		fields, err := networkFields(line, sep, max(3, lastColumn))
		if err != nil {
			return networkProfile{}, fmt.Errorf("边表第 %d 行引号格式错误，请确保每条边独占一行", lineNo)
		}
		if first && len(fields) >= 2 && networkEdgeHeader(fields[0], fields[1]) {
			header = 1
			continue
		}
		rows++
		if rows > 300_000 {
			return networkProfile{}, errors.New("本地体检最多支持 30 万条数据行，请提供分片或外部计算结果")
		}
		if len(fields) < 2 || strings.TrimSpace(fields[0]) == "" || strings.TrimSpace(fields[1]) == "" {
			invalid++
			continue
		}
		if len(fields) > 2 {
			extra++
		}
		if len(fields) < lastColumn {
			return networkProfile{}, fmt.Errorf("边表第 %d 行缺少所选的第 %d 列", lineNo, lastColumn)
		}
		weight := 1.0
		if opt.WeightColumn != 0 {
			weight, err = strconv.ParseFloat(strings.TrimSpace(fields[opt.WeightColumn-1]), 64)
			if err != nil || !(weight > 0) || math.IsInf(weight, 0) {
				return networkProfile{}, fmt.Errorf("边表第 %d 行第 %d 列权重须为有限正数", lineNo, opt.WeightColumn)
			}
		}
		var at *big.Rat
		if opt.TimeColumn != 0 {
			at, err = clock.parse(strings.TrimSpace(fields[opt.TimeColumn-1]))
			if err != nil {
				return networkProfile{}, fmt.Errorf("边表第 %d 行第 %d 列时间错误，%w", lineNo, opt.TimeColumn, err)
			}
		}
		u, v := node(strings.TrimSpace(fields[0])), node(strings.TrimSpace(fields[1]))
		if len(names) > 200_000 {
			return networkProfile{}, errors.New("本地体检最多支持 20 万个节点，请提供分片或外部计算结果")
		}
		if u == v {
			loops++
			continue
		}
		if !directed && u > v {
			u, v = v, u
		}
		summary.Events++
		key := [2]int{u, v}
		index := edges[key]
		if index != 0 {
			duplicates++
			if opt.WeightColumn != 0 {
				list[index-1].Weight += weight
			}
		} else {
			list = append(list, networkEdge{U: u, V: v, Weight: weight})
			index = len(list)
			edges[key] = index
			// Reciprocal arcs are distinct edges but a single weak adjacency.
			if edges[[2]int{v, u}] == 0 {
				adj[u] = append(adj[u], v)
				adj[v] = append(adj[v], u)
			}
		}
		if opt.TimeColumn != 0 {
			events = append(events, networkEvent{edge: index - 1, at: at, weight: weight})
		}
	}
	n, e := len(names), len(edges)
	if e == 0 {
		return networkProfile{}, errors.New("清洗后没有非自环边，请检查首两列是否分别为源节点和目标节点")
	}
	strength := make([]float64, n)
	for _, edge := range list {
		summary.TotalWeight += edge.Weight
		strength[edge.U] += edge.Weight
		strength[edge.V] += edge.Weight
		summary.MaxStrength = max(summary.MaxStrength, strength[edge.U], strength[edge.V])
	}
	if math.IsInf(summary.TotalWeight, 0) {
		return networkProfile{}, errors.New("边权之和超出浮点数范围，请缩放权重")
	}
	var maxDegree, isolated int
	var degree, squared float64
	for _, neighbors := range adj {
		k := len(neighbors)
		if k == 0 {
			isolated++
		}
		maxDegree = max(maxDegree, k)
		degree += float64(k)
		squared += float64(k) * float64(k)
	}
	components, largest := networkComponents(adj, nil)
	kind := "无向，反向记录按重边处理"
	density := float64(e) / float64(n) / float64(n-1)
	if directed {
		kind = fmt.Sprintf("有向，反向边分别计数，平均入度与出度均为 %.6f", float64(e)/float64(n))
	} else {
		density *= 2
	}
	card := fmt.Sprintf(`## 边表体检

- 首两列为源节点、目标节点。去除两端空白，区分大小写。空行及以 # 或 %% 开头的注释不计入数据行。
- 识别表头 %d 行，数据行 %d，剔除缺端点的无效行 %d、自环 %d。静态构图合并重边 %d 条。含额外列 %d 行，未指定的列不参与计算。
- 静态简单图（%s），N = %d，E = %d，密度 %.6f。保留仅见于自环的节点，无法识别边表之外的孤立节点。
- 下列指标取无向简单投影，反向边合并。平均度 %.6f，最大度 %d，度异质性 ⟨k²⟩/⟨k⟩ 为 %.6f。
- 连通分量 %d，孤立节点 %d，最大连通片 %d 个节点，占比 %.6f。有向图按弱连通统计。
`, header, rows, invalid, loops, duplicates, extra, kind, n, e, density, degree/float64(n), maxDegree, squared/degree, components, isolated, largest, float64(largest)/float64(n))
	weightRule := "未指定权重，每条唯一边权重为 1"
	if opt.WeightColumn != 0 {
		weightRule = fmt.Sprintf("权重取第 %d 列，同一条边的事件权重累加", opt.WeightColumn)
	}
	card += fmt.Sprintf("- 有效非自环事件 %d 条。%s。静态图总权重 %g，最大节点强度 %g（关联边权之和，有向图取入强度与出强度之和）。\n", summary.Events, weightRule, summary.TotalWeight, summary.MaxStrength)
	// Count closed wedges only when the exact computation is bounded, even for a star.
	wedges := (squared - degree) / 2
	switch {
	case wedges == 0:
		card += "- 无连通三元组，全局传递性无定义。\n"
	case wedges > 1_000_000:
		card += "- 连通三元组超过 100 万，本次未计算全局传递性。\n"
	default:
		closed := 0
		for _, neighbors := range adj {
			for i, u := range neighbors {
				for _, v := range neighbors[:i] {
					if edges[[2]int{u, v}] != 0 || edges[[2]int{v, u}] != 0 {
						closed++
					}
				}
			}
		}
		card += fmt.Sprintf("- 全局传递性 %.6f（闭合三元组数 / 连通三元组数）。\n", float64(closed)/wedges)
	}
	if opt.TimeColumn != 0 {
		snapshots, err := clock.snapshots(ctx, events, list, opt)
		if err != nil {
			return networkProfile{}, err
		}
		summary.Snapshots = snapshots
		card += clock.snapshotCard(snapshots, opt.TimeColumn)
	}
	profile := networkProfile{
		networkSummary: summary,
		Nodes:          n, Edges: e, Rows: rows, Header: header == 1, Invalid: invalid, Loops: loops,
		Duplicates: duplicates, Extra: extra, Largest: largest, BaselineEligible: n <= 20_000 && e <= 100_000,
		card: card,
	}
	if !withBaseline {
		return profile, ctx.Err()
	}
	if !profile.BaselineEligible {
		profile.baseline = "## 节点移除基线\n\n本图超过本地基线的规模上限（2 万个节点、10 万条有效边），已跳过移除实验。仅完成边表体检。"
		return profile, nil
	}
	profile.edges, profile.names = list, names
	var err error
	profile.baseline, err = networkRemovalBaseline(ctx, adj, names, largest)
	return profile, err
}

func networkComponents(adj [][]int, removed []int) (count, largest int) {
	seen := make([]bool, len(adj))
	for _, id := range removed {
		seen[id] = true
	}
	var queue []int
	for i := range adj {
		if seen[i] {
			continue
		}
		count++
		seen[i] = true
		queue = append(queue[:0], i)
		for head := 0; head < len(queue); head++ {
			for _, next := range adj[queue[head]] {
				if !seen[next] {
					seen[next] = true
					queue = append(queue, next)
				}
			}
		}
		largest = max(largest, len(queue))
	}
	return count, largest
}

func networkRemovalBaseline(ctx context.Context, adj [][]int, names []string, largest int) (string, error) {
	n := len(adj)
	k := max(1, n/10)
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int {
		if diff := len(adj[b]) - len(adj[a]); diff != 0 {
			return diff
		}
		return strings.Compare(names[a], names[b])
	})
	_, targeted := networkComponents(adj, order[:k])
	const runs, seed = 100, 2026
	random := rand.New(rand.NewSource(seed))
	draw := make([]int, k)
	var total, squares float64
	for range runs {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		for i, pos := range random.Perm(n)[:k] {
			draw[i] = order[pos]
		}
		_, size := networkComponents(adj, draw)
		total += float64(size)
		squares += float64(size * size)
	}
	mean := total / runs
	sd := math.Sqrt(max(0, (squares-total*mean)/(runs-1)))
	return fmt.Sprintf(`## 节点移除基线

使用静态无向简单投影，不使用权重和事件时间，固定预算 K = max(1, ⌊N/10⌋) = %d。按初始度降序一次移除，同度按节点标识的 UTF-8 字节序升序。以相同排序为抽样框，使用 Go math/rand（种子 %d）连续生成 %d 次随机排列，每次无放回取前 K 个节点。

| 策略 | 移除数 | 剩余最大连通片节点数 | 占原始 N 的比例 |
| --- | ---: | ---: | ---: |
| 未移除 | 0 | %d | %.6f |
| 初始度降序 | %d | %d | %.6f |
| 均匀随机均值 | %d | %.2f | %.6f |

随机组最大连通片节点数的样本标准差为 %.2f。这里只比较单一预算下的结构连通性，不能据此推断统计显著性、边的重要性、实际传播或干预效果。
`, k, seed, runs, largest, float64(largest)/float64(n), k, targeted, float64(targeted)/float64(n), k, mean, mean/float64(n), sd), nil
}
