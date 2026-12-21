package nativeui

import (
	"fmt"
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"neoread.local/server/internal/neoread"
)

type graphNode struct {
	Doc    neoread.Document
	X, Y   float32
	Radius float32
	Degree int
}

type graphEdge struct {
	From, To int
	Kind     string // "related" | "tag"
}

type graphLayout struct {
	Nodes []graphNode
	Edges []graphEdge
}

func computePaperGraph(docs []neoread.Document, includeSharedTags bool, query string) graphLayout {
	q := strings.ToLower(strings.TrimSpace(query))
	var papers []neoread.Document
	for _, d := range docs {
		if docLibrary(d) != ModePapers {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(docDisplayTitle(d)+" "+d.Author+" "+strings.Join(d.Tags, " ")), q) {
			continue
		}
		papers = append(papers, d)
	}
	n := len(papers)
	if n == 0 {
		return graphLayout{}
	}

	indexByID := make(map[string]int, n)
	nodes := make([]graphNode, n)
	for i, d := range papers {
		indexByID[d.ID] = i
		angle := (2 * math.Pi * float64(i)) / float64(n)
		ring := 0.34
		if n > 12 && i%2 == 1 {
			ring = 0.22
		}
		nodes[i] = graphNode{
			Doc:    d,
			X:      float32(0.5 + ring*math.Cos(angle)),
			Y:      float32(0.5 + ring*math.Sin(angle)),
			Radius: 14,
		}
	}

	seenEdge := map[[2]int]bool{}
	var edges []graphEdge
	addEdge := func(a, b int, kind string) {
		if a == b {
			return
		}
		if a > b {
			a, b = b, a
		}
		key := [2]int{a, b}
		if seenEdge[key] {
			return
		}
		seenEdge[key] = true
		edges = append(edges, graphEdge{From: a, To: b, Kind: kind})
		nodes[a].Degree++
		nodes[b].Degree++
	}

	for i, d := range papers {
		for _, rel := range d.Related {
			if j, ok := indexByID[rel]; ok {
				addEdge(i, j, "related")
			}
		}
	}

	if includeSharedTags {
		byTag := map[string][]int{}
		for i, d := range papers {
			for _, tag := range d.Tags {
				k := strings.ToLower(strings.TrimSpace(tag))
				if k != "" {
					byTag[k] = append(byTag[k], i)
				}
			}
		}
		for _, group := range byTag {
			if len(group) < 2 || len(group) > 12 {
				continue
			}
			for i := 0; i < len(group); i++ {
				for j := i + 1; j < len(group); j++ {
					addEdge(group[i], group[j], "tag")
				}
			}
		}
	}

	for i := range nodes {
		r := float32(12 + min(nodes[i].Degree*2, 12))
		nodes[i].Radius = r
	}
	return graphLayout{Nodes: nodes, Edges: edges}
}

func renderPaperGraph(app *AppStore) {
	includeTags := ui.NewSignal(true)
	zoom := ui.NewSignal(float32(1.0))
	var canvas ui.Element

	layoutMemo := ui.NewMemoFunc(func() graphLayout {
		return computePaperGraph(app.Docs.Get(), includeTags.Get(), app.SearchQuery.Get())
	}, nil)

	// Repaint canvas when graph data, selection, or zoom changes.
	ui.Effect(func() {
		_ = layoutMemo.Get()
		_ = app.SelectedDocID.Get()
		_ = zoom.Get()
		canvas.Repaint()
	})

	ui.Split(app.InspectorWidth, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			// Graph toolbar (compact so controls never wrap or clip even with inspector open).
			ui.Row().Style(s.Of(styleToolbar, s.Gap(6))).Children(func() {
				ui.Button("返回列表").Label("返回论文列表").Style(s.Shrink(0)).OnClick(func() { app.ActiveNav.Set(ViewAll) })
				ui.Checkbox(includeTags, "同标签").Label("显示同标签连线").Style(s.Shrink(0))
				ui.Spacer()
				ui.Text(func() string {
					g := layoutMemo.Get()
					return fmt.Sprintf("%d 节点 · %d 边", len(g.Nodes), len(g.Edges))
				}).Style(s.Of(styleMuted, s.NoWrap(true), s.Shrink(0)))
				ui.Button("−").Label("缩小").Style(s.Shrink(0)).OnClick(func() {
					zoom.Update(func(v float32) float32 { return max(0.5, v-0.15) })
				})
				ui.Button("100%").Label("重置").Style(s.Shrink(0)).OnClick(func() { zoom.Set(1.0) })
				ui.Button("+").Label("放大").Style(s.Shrink(0)).OnClick(func() {
					zoom.Update(func(v float32) float32 { return min(2.0, v+0.15) })
				})
			})

			// Interactive pure-MyGo vector canvas.
			ui.Box().
				Ref(&canvas).
				Label("论文引用图谱画布").
				Style(s.Width(s.Fill), s.Grow(1), s.Background(colorSurface)).
				OnPointer(func(ev ui.PointerEvent) {
					if ev.Kind != ui.PointerPress {
						return
					}
					bounds := canvas.Bounds()
					if bounds.W <= 0 || bounds.H <= 0 {
						return
					}
					g := layoutMemo.Peek()
					z := zoom.Peek()
					cx, cy := bounds.W/2, bounds.H/2
					for _, node := range g.Nodes {
						nx := cx + (node.X*bounds.W-cx)*z
						ny := cy + (node.Y*bounds.H-cy)*z
						dx := ev.X - nx
						dy := ev.Y - ny
						hitR := node.Radius*z + 6
						if dx*dx+dy*dy <= hitR*hitR {
							app.SelectedDocID.Set(node.Doc.ID)
							if ev.Clicks >= 2 {
								app.OpenDocument(node.Doc)
							}
							return
						}
					}
				}).
				Draw(func(p *ui.Painter, r ui.Rect) {
					g := layoutMemo.Peek()
					selectedID := app.SelectedDocID.Peek()
					z := zoom.Peek()
					cx := r.X + r.W/2
					cy := r.Y + r.H/2

					nodePos := func(node graphNode) (float32, float32) {
						return cx + (node.X*r.W-r.W/2)*z, cy + (node.Y*r.H-r.H/2)*z
					}

					// Draw edges.
					for _, e := range g.Edges {
						x0, y0 := nodePos(g.Nodes[e.From])
						x1, y1 := nodePos(g.Nodes[e.To])
						var edgePath ui.Path
						edgePath.MoveTo(x0, y0).LineTo(x1, y1)
						edgeColor := colorBorder
						width := float32(1.2)
						if e.Kind == "related" {
							edgeColor = colorBrand
							width = 2.0
						} else {
							edgePath.Dash(0, 4, 4)
						}
						p.StrokePath(&edgePath, width, edgeColor)
					}

					// Draw nodes.
					for _, node := range g.Nodes {
						nx, ny := nodePos(node)
						rad := node.Radius * z
						var circle ui.Path
						circle.Circle(nx, ny, rad)

						fill := colorBg
						stroke := colorInkMuted
						strokeW := float32(1.5)
						if node.Doc.ID == selectedID {
							fill = colorBrand
							stroke = colorInk
							strokeW = 2.5
						} else if node.Degree > 0 {
							fill = colorBrandSoft
							stroke = colorBrand
						}
						p.FillPath(&circle, fill)
						p.StrokePath(&circle, strokeW, stroke)
					}
				})

			// Compact clickable legend list under the canvas for keyboard & accessibility.
			ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12, 8, 12), s.Gap(6), s.Wrap(true), s.BorderWidth(1, 0, 0, 0), s.BorderColor(colorBorderSubtle)).Children(func() {
				ui.For(func() []graphNode { return layoutMemo.Get().Nodes }, func(n graphNode) string { return n.Doc.ID }, func(n graphNode) {
					ui.Button(docDisplayTitle(n.Doc)).Style(s.Dynamic(func() s.Attr {
						if app.SelectedDocID.Get() == n.Doc.ID {
							return styleBrandPill
						}
						return stylePill
					})).OnClick(func() {
						app.SelectedDocID.Set(n.Doc.ID)
					})
				})
			})
		})
	}, func() {
		renderPaperDetail(app)
	}).
		Second().
		Collapsed(func() bool { return !app.InspectorOpen.Get() }).
		Reset(340).
		Limits(ui.SplitLimits{FirstMin: 420, SecondMin: 280, SecondMax: 520}).
		Style(s.Width(s.Fill), s.Height(s.Fill))
}
