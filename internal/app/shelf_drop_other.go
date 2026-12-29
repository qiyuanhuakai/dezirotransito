//go:build !windows

package app

import "github.com/egoist/mygo"

func (a *application) installShelfDropTarget()           {}
func (a *application) installOrbDropTarget(*mygo.Window) {}
