package main

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type entryScroller interface {
	ScrollTo(int, style.Alignment, ...ui.Animation)
}

func (a *application) shelfSelection() *ui.Set[string] {
	if a.selected == nil {
		a.selected = ui.NewSet[string]()
	}
	return a.selected
}

func (a *application) tagSelection() *ui.Set[string] {
	if a.tagSelected == nil {
		a.tagSelected = ui.NewSet[string]()
	}
	return a.tagSelected
}

func (a *application) scrollEntries(i int) {
	if a.entriesScroll != nil {
		a.entriesScroll.ScrollTo(i, style.Center)
	}
}

func (a *application) applyPendingEntryScroll() {
	if a.pendingEntryScroll != nil {
		a.scrollEntries(*a.pendingEntryScroll)
		a.pendingEntryScroll = nil
	}
}

func (a *application) keepScroll(el ui.Element, key string) {
	// A replacement view can be built before the previous view's cleanup.
	// Bind the live state so the first layout already has the current offset.
	if a.scrollPositions == nil {
		a.scrollPositions = make(map[string]*ui.ScrollState)
	}
	if a.scrollPositions[key] == nil {
		a.scrollPositions[key] = ui.NewScrollState()
	}
	el.TrackScroll(a.scrollPositions[key])
}

// The file and preference models are also used while the windows are closed.
// Redraw the affected content when that model changes, independently of painting.
func observeModel(revision **ui.Signal[uint64], draw func()) {
	if *revision == nil {
		*revision = ui.NewSignal(uint64(0))
	}
	signal := *revision
	c := ui.Current()
	viewport := c.Size()
	vibrancy := c.Vibrancy()
	type modelView struct {
		revision uint64
		viewport ui.Size
		prefs    ui.Preferences
		vibrant  bool
	}
	ui.DynamicOn(func() modelView {
		return modelView{signal.Get(), viewport.Get(), c.Preferences(), vibrancy.Get()}
	}, func(modelView) { draw() })
}

func notifyModel(revision *ui.Signal[uint64]) {
	if revision != nil {
		revision.Set(revision.Peek() + 1)
	}
}

func boundField[T comparable](value *T) *ui.Signal[T] {
	signal := ui.NewSignal(*value)
	whenChanged(signal, func(next T) { *value = next })
	return signal
}

func whenChanged[T comparable](signal *ui.Signal[T], changed func(T)) {
	last := signal.Peek()
	ui.Watch(signal.Get, func(value, _ T) {
		if value != last {
			last = value
			changed(value)
		}
	})
}

func measureLabel(c *ui.Context, label string, size float32, weight int) float32 {
	return ui.ShapeText(label, style.Of(style.Font(c.Theme().Font), style.FontSize(size), style.FontWeight(style.Weight(weight))), 0).Width
}
