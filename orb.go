package main

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

const (
	orbRadius     = 236
	orbHub        = 69
	orbDivider    = 148
	orbRim        = orbRadius - 3
	orbInnerLimit = 6
	orbOuterLimit = 8
)

type orbCollection struct {
	name  string
	paths []string
	batch bool
}

type orbGesture struct {
	pressed, exporting bool
	moved, toggle      bool
	ring, index        int
	start, last        ui.Point
	picked             [orbOuterLimit]bool
	inner              []orbCollection
	outer              []string
	fromShelf          bool
}

func (a *application) orbCollections() []orbCollection {
	var groups []orbCollection
	batches := make(map[uint64]int)
	for _, item := range a.state.Entries {
		if a.metadata[pathKey(item.Path)].missing {
			continue
		}
		index, exists := batches[item.Batch]
		if !exists {
			index = len(groups)
			batches[item.Batch] = index
			groups = append(groups, orbCollection{name: fmt.Sprintf(tr("批次 %d"), item.Batch), batch: true})
		}
		groups[index].paths = append(groups[index].paths, item.Path)
	}
	slices.Reverse(groups)
	for _, tag := range a.state.Tags {
		if valid := a.tagDragPaths(tag.Paths, false); len(valid) > 0 {
			groups = append(groups, orbCollection{name: tag.Name, paths: valid})
		}
	}
	return groups
}

func orbPage[T any](items []T, page *int, limit int) []T {
	*page = min(max(0, *page), max(0, (len(items)-1)/limit))
	start := *page * limit
	return items[start:min(len(items), start+limit)]
}

type orbGeometry string

func (geometry orbGeometry) size() (int, int) {
	if geometry == "top" || geometry == "bottom" {
		return 2 * orbRadius, orbRadius
	}
	return orbRadius, 2 * orbRadius
}

func (geometry orbGeometry) bounds(work mygo.Rectangle, offset float64) mygo.Rectangle {
	width, height := geometry.size()
	if width > work.Width || height > work.Height {
		return mygo.Rectangle{}
	}
	side := string(geometry)
	box := dockRect(work, side, width, height, offset)
	lip := edgeBounds(work, side, false, offset)
	if width < height {
		box.Y = max(work.Y, min(work.Y+work.Height-height, lip.Y+(lip.Height-height)/2))
	} else {
		box.X = max(work.X, min(work.X+work.Width-width, lip.X+(lip.Width-width)/2))
	}
	return box
}

func (geometry orbGeometry) project(depth, along float32) (x, y float32) {
	switch geometry {
	case "right":
		return orbRadius - depth, orbRadius + along
	case "top":
		return orbRadius + along, depth
	case "bottom":
		return orbRadius + along, orbRadius - depth
	default:
		return depth, orbRadius + along
	}
}

func (geometry orbGeometry) offset(p ui.Point) (distance, fraction float64) {
	var depth, along float32
	switch geometry {
	case "right":
		depth, along = orbRadius-p.X, p.Y-orbRadius
	case "top":
		depth, along = p.Y, p.X-orbRadius
	case "bottom":
		depth, along = orbRadius-p.Y, p.X-orbRadius
	default:
		depth, along = p.X, p.Y-orbRadius
	}
	if depth < 0 {
		return math.Inf(1), 0
	}
	return math.Hypot(float64(depth), float64(along)), math.Atan2(float64(along), float64(depth))/math.Pi + .5
}

func (geometry orbGeometry) hit(p ui.Point, inner, outer int) (ring, segment int) {
	r, fraction := geometry.offset(p)
	switch {
	case r < orbHub:
		return 0, 0
	case r < orbDivider && inner != 0:
		return 1, min(inner-1, int(fraction*float64(inner)))
	case r >= orbDivider && r <= orbRim && outer != 0:
		return 2, min(outer-1, int(fraction*float64(outer)))
	default:
		return -1, -1
	}
}

func (g *orbGesture) move(geometry orbGeometry, p ui.Point, outer int) {
	if !g.pressed || g.exporting || g.ring != 2 {
		return
	}
	g.moved = g.moved || math.Hypot(float64(p.X-g.start.X), float64(p.Y-g.start.Y)) >= 4
	r, _ := geometry.offset(p)
	previousRadius, _ := geometry.offset(g.last)
	g.pickAlong(geometry, p, outer)
	g.last = p
	g.exporting = r >= orbRim && r > previousRadius+.5 &&
		math.Hypot(float64(p.X-g.start.X), float64(p.Y-g.start.Y)) >= 8
}

// Split a pointer segment at each ring boundary and sector divider.
// The midpoint of every resulting interval identifies the crossed sector.
func (g *orbGesture) pickAlong(geometry orbGeometry, end ui.Point, count int) {
	centerX, centerY := geometry.project(0, 0)
	x, y := float64(g.last.X-centerX), float64(g.last.Y-centerY)
	dx, dy := float64(end.X-g.last.X), float64(end.Y-g.last.Y)
	lengthSquared := dx*dx + dy*dy
	if lengthSquared == 0 || count == 0 {
		return
	}
	var storage [2 + 4 + orbOuterLimit + 1]float64
	cuts := append(storage[:0], 0, 1)
	add := func(at float64) {
		if at > 0 && at < 1 {
			cuts = append(cuts, at)
		}
	}
	dot := x*dx + y*dy
	for _, radius := range []float64{orbDivider, orbRim} {
		discriminant := dot*dot - lengthSquared*(x*x+y*y-radius*radius)
		if discriminant > 0 {
			root := math.Sqrt(discriminant)
			add((-dot - root) / lengthSquared)
			add((-dot + root) / lengthSquared)
		}
	}
	for i := range count + 1 {
		rayX, rayY := geometry.point(orbRim, float64(i)/float64(count))
		rx, ry := float64(rayX-centerX), float64(rayY-centerY)
		if denominator := dx*ry - dy*rx; denominator != 0 {
			add((y*rx - x*ry) / denominator)
		}
	}
	slices.Sort(cuts)
	for i := 1; i < len(cuts); i++ {
		at := (cuts[i-1] + cuts[i]) / 2
		point := ui.Point{X: g.last.X + float32(at*dx), Y: g.last.Y + float32(at*dy)}
		if ring, sector := geometry.hit(point, 0, count); ring == 2 {
			g.picked[sector] = true
		}
	}
}

func (geometry orbGeometry) point(radius, fraction float64) (float32, float32) {
	angle := (fraction - .5) * math.Pi
	return geometry.project(float32(radius*math.Cos(angle)), float32(radius*math.Sin(angle)))
}

func (geometry orbGeometry) wedge(from, to float64, index, count int, gap float64) ui.Path {
	var path ui.Path
	start, end := float64(index)/float64(count)+gap, float64(index+1)/float64(count)-gap
	for i := range 33 {
		x, y := geometry.point(to, start+(end-start)*float64(i)/32)
		if i == 0 {
			path.MoveTo(x, y)
		} else {
			path.LineTo(x, y)
		}
	}
	for i := range 33 {
		x, y := geometry.point(from, end-(end-start)*float64(i)/32)
		path.LineTo(x, y)
	}
	path.Close()
	return path
}

func (a *application) drawOrb() {
	a.drawOrbWithDrag(a.startOrbDrag)
}

func (a *application) drawOrbWithDrag(startDrag func([]string, bool)) {
	c := ui.Current()
	geometry := orbGeometry(a.state.Preferences.Edge)
	groups := a.orbCollections()
	inner := orbPage(groups, &a.orbGroupPage, orbInnerLimit)
	a.orbGroup = min(max(0, a.orbGroup), max(0, len(inner)-1))
	var files []string
	if len(inner) > 0 {
		files = inner[a.orbGroup].paths
	}
	outer := orbPage(files, &a.orbFilePage, orbOuterLimit)
	g := &a.orbDrag
	if g.pressed {
		inner, outer = g.inner, g.outer
	} else if !slices.Equal(g.outer, outer) {
		g.picked = [orbOuterLimit]bool{}
	}
	if len(outer) == 0 && len(inner) == 0 {
		*g = orbGesture{}
	}
	box := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Cursor(s.CursorPointer)).Label(tr("浮球快捷栏")).Description(tr("浮球翻页"))
	incoming := ui.NewSignal(false)
	type sector struct{ ring, index int }
	hover := ui.NewSignal(sector{-1, -1})
	box.Tooltip(func() string {
		at := hover.Get()
		if at.ring == 1 && at.index >= 0 && at.index < len(inner) {
			return inner[at.index].name
		}
		return ""
	})
	pressed := ui.NewSignal(g.pressed)
	move := func(point ui.Point) {
		distance, _ := geometry.offset(point)
		ring, index := geometry.hit(point, len(inner), len(outer))
		hover.Set(sector{ring, index})
		box.Repaint()
		if distance <= orbRadius {
			a.orbSawPointer = true
			a.trackOrb(true)
		} else if a.orbSawPointer {
			a.trackOrb(incoming.Peek() || g.pressed || a.dragging)
		}
	}
	box.OnDataDragOver(func(_ transfer.Offer, over bool) {
		over = over && !a.dragging
		incoming.Set(over)
		a.setEdgeHover(over)
		a.trackOrb(over || g.pressed)
	}).OnDataDrop(shelfDrop, func(drop transfer.Drop) {
		if !a.dragging {
			a.receiveShelfDrop(drop.Data, a.receiveEdgeFiles)
		}
	}).OnHover(func(in bool) {
		if !in {
			hover.Set(sector{-1, -1})
			box.Repaint()
			a.trackOrb(incoming.Peek() || g.pressed || a.dragging)
		}
	}).OnPointerMove(func(x, y float32) { move(ui.Point{X: x, Y: y}) })
	box.OnPointer(func(ev ui.PointerEvent) {
		point := ui.Point{X: ev.X, Y: ev.Y}
		ring, index := geometry.hit(point, len(inner), len(outer))
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 || ring < 0 {
				return
			}
			picked := g.picked
			*g = orbGesture{pressed: true, ring: ring, index: index, start: point, last: point, inner: inner, outer: outer}
			pressed.Set(true)
			if ring == 1 {
				g.fromShelf = inner[index].batch
			} else if ring == 2 {
				g.fromShelf = inner[a.orbGroup].batch
				multi := ev.Mods&(ui.Ctrl|ui.Cmd) != 0
				if multi || picked[index] {
					g.picked = picked
				}
				g.toggle = multi && picked[index]
				g.picked[index] = true
			}
		case ui.PointerMove:
			move(point)
			g.move(geometry, point, len(outer))
			if g.pressed && (g.exporting || g.ring == 1 && math.Hypot(float64(point.X-g.start.X), float64(point.Y-g.start.Y)) >= 6) {
				paths, fromShelf := g.dragPaths(), g.fromShelf
				*g = orbGesture{}
				pressed.Set(false)
				startDrag(paths, fromShelf)
			}
		case ui.PointerCancel:
			*g = orbGesture{}
			pressed.Set(false)
		case ui.PointerRelease:
			if ev.Button != 0 || !g.pressed {
				return
			}
			left, selected := g.ring, g.index
			g.pressed, g.exporting = false, false
			pressed.Set(false)
			if left == 0 && ring == 0 {
				a.closeDetail()
				a.show("")
			} else if left == 1 && ring == 1 {
				a.orbGroup, a.orbFilePage = index, 0
				g.picked = [orbOuterLimit]bool{}
				notifyModel(a.edgeRevision)
			} else if left == 2 && ring == 2 && index == selected && !g.moved && g.toggle {
				g.picked[index] = false
			}
		}
		box.Repaint()
	}).OnScroll(func(ev ui.ScrollEvent) bool {
		if g.pressed || ev.DY == 0 {
			return false
		}
		direction := 1
		if ev.DY < 0 {
			direction = -1
		}
		ring, _ := geometry.hit(ui.Point{X: ev.X, Y: ev.Y}, len(inner), len(outer))
		if ring == 2 {
			a.orbFilePage += direction
		} else {
			a.orbGroupPage += direction
			a.orbGroup, a.orbFilePage = 0, 0
		}
		g.picked = [orbOuterLimit]bool{}
		notifyModel(a.edgeRevision)
		return true
	})
	palette := *c.Theme()
	box.Draw(func(p *ui.Painter, _ ui.Rect) {
		hovered := hover.Peek()
		plate := geometry.wedge(0, orbRadius, 0, 1, 0)
		// The Native surface and border may both be translucent. Keep only the corners clear.
		base := palette.Surface.Mix(palette.Border, .22)
		base.A = 255
		p.FillPath(&plate, base)
		p.StrokePath(&plate, 1, palette.Border)
		for _, ring := range []struct {
			min, max float64
			n, id    int
		}{{orbHub + 2, orbDivider - 1, len(inner), 1}, {orbDivider + 2, orbRim, len(outer), 2}} {
			for i := range ring.n {
				path := geometry.wedge(ring.min, ring.max, i, ring.n, .005)
				fill := palette.Surface
				if hovered.ring == ring.id && hovered.index == i {
					fill = palette.SurfaceHover
				}
				if ring.id == 1 && i == a.orbGroup || ring.id == 2 && g.picked[i] {
					fill = palette.Selection
				}
				p.FillPath(&path, fill)
				p.StrokePath(&path, 1, palette.Border)
			}
		}
	})
	box.Children(func() {
		ui.Dynamic(func() {
			hovered := hover.Get()
			showDetails := hovered.ring == 2 && !pressed.Get() && !a.dragging && !incoming.Get()
			if !showDetails {
				hubX, hubY := geometry.project(31, 0)
				ui.Column().Style(s.Position(s.Absolute), s.Left(hubX-29), s.Top(hubY-27), s.Width(58), s.Height(54), s.Align(s.Center), s.Justify(s.Center), s.Gap(3)).PassThrough(true).Children(func() {
					if a.icon != nil {
						ui.Image(a.icon).Style(s.Width(24), s.Height(24)).PassThrough(true)
					}
					pages, filePages := max(1, (len(groups)+orbInnerLimit-1)/orbInnerLimit), max(1, (len(files)+orbOuterLimit-1)/orbOuterLimit)
					if pages > 1 || filePages > 1 {
						ui.Textf("%d/%d · %d/%d", a.orbGroupPage+1, pages, a.orbFilePage+1, filePages).
							Style(s.FontSize(10), s.TextColor(palette.TextMuted)).PassThrough(true)
					}
				})
			}
			for i, group := range inner {
				geometry.label(group.name, (orbHub+orbDivider)/2, i, len(inner), false)
			}
			var hoveredFile fileMetadata
			for i, file := range outer {
				meta := a.metadataFor(file)
				geometry.fileBadge(file, meta, i, len(outer))
				if hovered.ring == 2 && hovered.index == i {
					hoveredFile = meta
				}
			}
			if showDetails {
				geometry.fileDetails(outer[hovered.index], hoveredFile)
			}
		})
	})
}

func (g orbGesture) dragPaths() []string {
	if g.ring == 1 {
		return g.inner[g.index].paths
	}
	var paths []string
	for i, file := range g.outer {
		if g.picked[i] {
			paths = append(paths, file)
		}
	}
	return paths
}

func (geometry orbGeometry) fileBadge(path string, meta fileMetadata, index, count int) {
	const radius = (orbDivider + orbRim) / 2
	x, y := geometry.point(radius, (float64(index)+.5)/float64(count))
	glyph, ink := fileTypeGlyph(path, meta)
	width, _ := geometry.size()
	ui.Icon(glyph).Style(s.Position(s.Absolute), s.Left(max(2, min(x-8, float32(width)-18))), s.Top(y-18), s.Width(16), s.Height(16), s.TextColor(ink)).PassThrough(true)
	geometry.label(filepath.Base(path), radius, index, count, true)
}

func (geometry orbGeometry) fileDetails(path string, meta fileMetadata) {
	kind := tr("文件")
	if extension := strings.TrimPrefix(filepath.Ext(path), "."); extension != "" {
		kind = strings.ToUpper(extension)
	}
	switch {
	case meta.missing:
		kind = tr("位置失效")
	case meta.directory:
		kind = tr("文件夹")
	case !meta.checked.IsZero():
		kind += " · " + byteLabel(float64(meta.bytes))
	}
	// Keep all four corners inside the hub so the inner ring stays visible.
	width, height, depth := float32(60), float32(52), float32(32)
	if geometry == "top" || geometry == "bottom" {
		width, height, depth = 96, 42, 23
	}
	x, y := geometry.project(depth, 0)
	ui.Column().Style(s.Position(s.Absolute), s.Left(x-width/2), s.Top(y-height/2), s.Width(width), s.Height(height), s.Padding(3, 2), s.Justify(s.Center), s.Gap(2)).Label(tr("文件详情")).Description(path).PassThrough(true).Children(func() {
		ui.Text(filepath.Base(path)).Style(s.Width(s.Fill), s.MaxLines(2), s.Ellipsis("…"), s.TextAlign(s.Center), s.FontSize(11), s.FontWeight(650)).PassThrough(true)
		ui.Text(kind).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.TextAlign(s.Center), s.FontSize(9), s.TextColor(s.Palette.TextMuted)).PassThrough(true)
	})
}

func (geometry orbGeometry) label(label string, radius float64, i, n int, filename bool) {
	c := ui.Current()
	x, y := geometry.point(radius, (float64(i)+.5)/float64(n))
	width := float32(88)
	panelWidth, panelHeight := geometry.size()
	if panelWidth > panelHeight {
		// Near the middle of a horizontal arc, adjacent labels share a baseline.
		width = min(width, float32(2*radius*math.Sin(math.Pi/(2*float64(n)))-10))
	}
	const fontSize, weight = 11, 600
	if filename {
		textWidth := measureLabel(c, label, fontSize, weight)
		if textWidth > width {
			if name := strings.TrimSuffix(label, filepath.Ext(label)); name != "" {
				label = name
			}
		}
	}
	if filename {
		y += 8
	}
	ui.Text(label).Style(s.Position(s.Absolute), s.Left(max(4, min(x-width/2, float32(panelWidth)-width-4))), s.Top(max(1, min(y-9, float32(panelHeight)-19))), s.Width(width), s.Height(18), s.SingleLine(true), s.Ellipsis("…"), s.TextAlign(s.Center), s.FontSize(fontSize), s.FontWeight(s.Weight(

		weight))).PassThrough(true)
}
