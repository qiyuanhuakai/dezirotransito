package main

import (
	"image"
	"math"
	"time"
)

// Distances are sampled pointer coordinates. A reversal must complete a leg
// and move back far enough to filter out pointer jitter.
type shakeGesture struct {
	Leg        int `json:"leg"`
	Turns      int `json:"turns"`
	WindowMS   int `json:"windowMs"`
	CooldownMS int `json:"cooldownMs"`
}

func defaultShakeGesture() shakeGesture { return shakeGesture{30, 3, 640, 1150} }

// Back off only after sustained inactivity. A button press always switches
// directly to full-rate gesture sampling, even if the input clock is stale.
type shakePoll struct {
	stamp                 uint32
	quietSince, nextCheck time.Time
}

func (p *shakePoll) delay(now time.Time, held bool, windowMS int, stamp func() (uint32, bool)) time.Duration {
	const normal = 100 * time.Millisecond
	if held {
		*p = shakePoll{}
		return 14 * time.Millisecond
	}
	if windowMS < 500 {
		return normal
	}
	if !now.Before(p.nextCheck) {
		p.nextCheck = now.Add(time.Second)
		tick, ok := stamp()
		if !ok {
			p.quietSince = time.Time{}
		} else if p.quietSince.IsZero() || tick != p.stamp {
			p.stamp, p.quietSince = tick, now
		}
	}
	if !p.quietSince.IsZero() && now.Sub(p.quietSince) >= 5*time.Second {
		return 200 * time.Millisecond
	}
	return normal
}
func (p shakeGesture) normalized() shakeGesture {
	p.Leg = max(12, min(100, p.Leg))
	p.Turns = max(2, min(6, p.Turns))
	p.WindowMS = max(250, min(1800, p.WindowMS))
	p.CooldownMS = max(0, min(3000, p.CooldownMS))
	return p
}

type shakeDetector struct {
	started                time.Time
	lastTrigger            time.Time
	first, leg, extreme    image.Point
	axis, direction, turns int
	distance               int
}

func (d *shakeDetector) sample(p image.Point, held bool, now time.Time, cfg shakeGesture) bool {
	if !held || now.Sub(d.lastTrigger) < time.Duration(cfg.CooldownMS)*time.Millisecond {
		d.started = time.Time{}
		return false
	}
	if d.started.IsZero() || now.Sub(d.started) > time.Duration(cfg.WindowMS)*time.Millisecond {
		*d = shakeDetector{started: now, lastTrigger: d.lastTrigger, first: p, leg: p, extreme: p}
		return false
	}
	if d.direction == 0 {
		delta := p.Sub(d.first)
		dx, dy := abs(delta.X), abs(delta.Y)
		if max(dx, dy) < cfg.Leg*4/5 {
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
	if delta > -cfg.Leg*4/5 || leg < cfg.Leg {
		return false
	}
	d.turns++
	d.distance += leg
	d.leg, d.extreme = d.extreme, p
	d.direction = -d.direction
	net := p.Sub(d.first)
	if d.turns >= cfg.Turns && d.distance >= cfg.Leg*cfg.Turns*14/9 && math.Hypot(float64(net.X), float64(net.Y)) <= float64(d.distance)/2 {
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
