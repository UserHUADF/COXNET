package workbench

import (
	"fmt"
	"html"
	"math"
	"strings"

	"research-agent/internal/netsci"
)

// Draw from the stored measurements so downloads never re-read a newer edge list.
func (r networkExperiment) svg() string {
	const navy, teal, orange, muted = "#172e49", "#007c76", "#c15119", "#536a81"
	const left, width, height = 94, 760, 148
	p, n := r.Profile, r.Null
	h := 106 + 84
	if len(r.Removal) > 0 {
		h += 292
	}
	if len(n.Samples) > 0 {
		h += 216
	}
	if len(p.Snapshots) > 0 {
		h += 278
	}
	var b strings.Builder
	draw := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }
	text := func(x, y, size int, anchor, color, label string) {
		draw(`<text x="%d" y="%d" font-size="%d" text-anchor="%s" fill="%s">%s</text>`, x, y, size, anchor, color, html.EscapeString(label))
	}
	draw(`<svg xmlns="http://www.w3.org/2000/svg" width="920" height="%d" viewBox="0 0 920 %d" font-family="Arial, sans-serif"><title>Network experiment</title><desc>Input SHA-256 %s</desc><rect width="920" height="%d" fill="white"/>`, h, h, html.EscapeString(r.SHA256), h)
	mode := "undirected"
	if r.Directed {
		mode = "directed · weak connectivity"
	}
	if r.Options.WeightColumn != 0 {
		mode += " · weighted"
	}
	text(38, 40, 27, "start", navy, "Network experiment")
	text(882, 39, 16, "end", muted, fmt.Sprintf("SHA-256   %.12s", r.SHA256))
	text(38, 73, 18, "start", muted, fmt.Sprintf("%d nodes   /   %d unique edges   /   %d events      ·      %s", p.Nodes, p.Edges, p.Events, mode))
	y := 106
	panel := func(title, legend string) {
		draw(`<path d="M38 %dH882" stroke="#b5c7d1"/>`, y-13)
		text(38, y+19, 21, "start", navy, title)
		text(882, y+19, 16, "end", muted, legend)
	}
	grid := func(top, peak int, suffix string) {
		for i := 0; i <= 4; i++ {
			py := top + height - height*i/4
			draw(`<path d="M%d %dh%d" stroke="#dbe3e9"/>`, left, py, width)
			text(left-13, py+5, 15, "end", muted, fmt.Sprint(peak*i/4)+suffix)
		}
	}
	if len(r.Removal) > 0 {
		panel("A    Edge removal", "Largest component / original node count")
		top := y + 76
		grid(top, 100, "%")
		x := func(k int) int { return left + width*k/r.Removal[len(r.Removal)-1].K }
		for _, v := range r.Removal {
			text(x(v.K), top+height+23, 15, "middle", muted, fmt.Sprint(v.K))
			if v.RandomSD > 0 {
				upper := max(0.0, 1-v.Random-v.RandomSD)
				lower := min(1.0, 1-v.Random+v.RandomSD)
				draw(`<path d="M%d %.2fV%.2f" stroke="%s" stroke-width="2" opacity="0.65"/>`, x(v.K), float64(top)+height*upper, float64(top)+height*lower, muted)
			}
		}
		text(474, top+height+48, 16, "middle", muted, "Edges removed")
		curve := func(offset int, color, label, dash string, value func(netsci.RemovalPoint) float64) {
			draw(`<path d="M%d %dh33" fill="none" stroke="%s" stroke-width="3" stroke-dasharray="%s"/>`, offset, y+48, color, dash)
			text(offset+44, y+53, 16, "start", color, label)
			var points strings.Builder
			for _, v := range r.Removal {
				fmt.Fprintf(&points, "%d,%.2f ", x(v.K), float64(top+height)-height*value(v))
			}
			draw(`<polyline fill="none" stroke="%s" stroke-width="3" stroke-dasharray="%s" points="%s"/>`, color, dash, points.String())
		}
		curve(left, teal, "Degree product", "none", func(v netsci.RemovalPoint) float64 { return v.Degree })
		if r.Options.WeightColumn > 0 {
			curve(317, orange, "Edge weight", "9 5", func(v netsci.RemovalPoint) float64 { return v.Weight })
		}
		curve(520, navy, "Random mean ± SD (100 trials)", "3 4", func(v netsci.RemovalPoint) float64 { return v.Random })
		y += 292
	}
	if len(n.Samples) == 0 {
		if len(r.Removal) == 0 {
			panel("Network profile", "Size limit")
		} else {
			panel("B    Degree-preserving null model", "Undirected simple projection")
		}
		text(38, y+54, 16, "start", muted, n.Reason)
	} else {
		panel("B    Degree-preserving null model", "Global transitivity · undirected simple projection")
		// Scale the horizontal axis to keep low-transitivity distributions visible.
		limit := n.Observed
		for _, v := range n.Samples {
			limit = max(limit, v)
		}
		if limit == 0 {
			limit = 1
		}
		unit := math.Pow10(int(math.Floor(math.Log10(limit))))
		limit = math.Ceil(limit/unit) * unit
		var counts [20]int
		peak := 0
		for _, v := range n.Samples {
			i := min(len(counts)-1, int(v/limit*float64(len(counts))))
			counts[i]++
			peak = max(peak, counts[i])
		}
		top := y + 76
		peak = (peak + 3) / 4 * 4
		grid(top, peak, "")
		for i, count := range counts {
			bar := height * count / peak
			draw(`<rect x="%d" y="%d" width="36" height="%d" fill="%s"/>`, left+38*i+1, top+height-bar, bar, teal)
		}
		for i := 0; i <= 5; i++ {
			text(left+width*i/5, top+height+23, 15, "middle", muted, fmt.Sprintf("%.3g", limit*float64(i)/5))
		}
		text(left, y+52, 16, "start", teal, fmt.Sprintf("Frequency (%d samples)   ·   Mean %.4g", len(n.Samples), n.Mean))
		text(left+width, y+52, 16, "end", orange, fmt.Sprintf("Observed %.4g", n.Observed))
		draw(`<path d="M%.2f %dv%d" stroke="%s" stroke-width="4"/>`, left+width*n.Observed/limit, top-5, height+5, orange)
		note := n.Reason
		if n.P != nil && n.Z != nil {
			note = fmt.Sprintf("Transitivity      ·      z = %.3f      ·      Upper-tail p = %.4f", *n.Z, *n.P)
		}
		text(474, top+height+50, 16, "middle", navy, note)
		y += 300
	}
	if len(p.Snapshots) > 0 {
		if len(n.Samples) == 0 {
			y += 84
		}
		title := "C    Time windows"
		if len(r.Removal) == 0 {
			title = "Time windows"
		}
		panel(title, "Event and unique edge counts")
		top := y + 76
		peak := 0
		for _, s := range p.Snapshots {
			peak = max(peak, s.Events)
		}
		peak = (peak + 3) / 4 * 4
		grid(top, peak, "")
		for i, item := range []struct{ color, label string }{{teal, "Events"}, {navy, "Unique edges"}} {
			x := left + 110*i
			draw(`<rect x="%d" y="%d" width="13" height="13" fill="%s"/>`, x, y+40, item.color)
			text(x+20, y+52, 16, "start", item.color, item.label)
		}
		slot := float64(width) / float64(len(p.Snapshots))
		barW := min(38.0, slot*0.36)
		for i, s := range p.Snapshots {
			cx := left + (float64(i)+0.5)*slot
			bar := func(x float64, v int, color string) {
				bh := float64(height*v) / float64(peak)
				draw(`<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="%s"/>`, x, float64(top+height)-bh, barW, bh, color)
			}
			bar(cx-barW-1, s.Events, teal)
			bar(cx+1, s.Edges, navy)
			text(int(cx), top+height+22, 15, "middle", muted, fmt.Sprint(s.Index))
		}
		text(474, top+height+47, 16, "middle", muted, "Window index (chronological)")
	}
	b.WriteString("</svg>")
	return b.String()
}
