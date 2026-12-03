package main

import (
	"image"
	"math"
	"time"
)

const shakeWindow = 640 * time.Millisecond

type shakeDetector struct {
	started                time.Time
	lastTrigger            time.Time
	first, leg, extreme    image.Point
	axis, direction, turns int
	distance               int
}

func (d *shakeDetector) sample(p image.Point, held bool, now time.Time) bool {
	if !held || now.Sub(d.lastTrigger) < 1150*time.Millisecond {
		d.started = time.Time{}
		return false
	}
	if d.started.IsZero() || now.Sub(d.started) > shakeWindow {
		*d = shakeDetector{started: now, lastTrigger: d.lastTrigger, first: p, leg: p, extreme: p}
		return false
	}
	if d.direction == 0 {
		delta := p.Sub(d.first)
		dx, dy := abs(delta.X), abs(delta.Y)
		if max(dx, dy) < 24 {
			return false
		}
		if dy > dx {
			d.axis = 1
		}
		d.direction = 1
		if d.coordinate(p) < d.coordinate(d.first) {
			d.direction = -1
		}
		d.extreme = p
		return false
	}
	delta := (d.coordinate(p) - d.coordinate(d.extreme)) * d.direction
	if delta >= 0 {
		d.extreme = p
		return false
	}
	leg := abs(d.coordinate(d.extreme) - d.coordinate(d.leg))
	if delta > -24 || leg < 30 {
		return false
	}
	d.turns++
	d.distance += leg
	d.leg, d.extreme = d.extreme, p
	d.direction = -d.direction
	net := p.Sub(d.first)
	if d.turns >= 3 && d.distance >= 140 && math.Hypot(float64(net.X), float64(net.Y)) <= float64(d.distance)/2 {
		d.lastTrigger, d.started = now, time.Time{}
		return true
	}
	return false
}

func (d *shakeDetector) coordinate(p image.Point) int {
	if d.axis == 1 {
		return p.Y
	}
	return p.X
}

func abs(a int) int {
	return max(a, -a)
}
