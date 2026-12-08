package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

func newUITester[W int | float32, H int | float32](draw func(), width W, height H) *ui.Tester {
	return ui.NewTester(draw, float32(width), float32(height))
}

func clickAtWith(tester *ui.Tester, mods ui.Modifiers, point ui.Point) {
	tester.Press(point, mods)
	tester.Release(point)
}

func clickWith(tester *ui.Tester, mods ui.Modifiers, label string) error {
	row, ok := tester.Find(label)
	if !ok {
		return fmt.Errorf("missing control %q", label)
	}
	clickAtWith(tester, mods, ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	return nil
}
