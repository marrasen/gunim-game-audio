package synth

import "math"

// A drum's own distortion and filter, [Drum.Drive] and [Drum.Filter],
// and how its velocity plays, [Drum.Velocity].

const (
	// filterLow and filterHigh are the cutoffs, in Hz, that Filter closes
	// to: filterLow at -1, which lets only the lows through, and
	// filterHigh at 1, which lets only the highs through.
	filterLow, filterHigh = 100, 6000
	// filterOpen and filterFloor are the cutoffs it starts from at 0.
	filterOpen, filterFloor = 18000, 20
	// driveMost is how far Drive turns the sound up into the distortion,
	// in decibels, and driveRef the level that comes out as loud as it
	// went in.
	driveMost, driveRef = 30, 0.7
	// driveFade is how much a driven drum keeps of its sound each frame
	// as it ends, as the distortion holds up what else is past hearing.
	driveFade = 0.997
)

// drumFX is a drum's distortion and its filter after it.
type drumFX struct {
	// pre is the gain into the distortion, 0 for none, and post the gain
	// after it.
	pre, post float32
	// side is -1 for a filter that lets the lows through, 1 for one that
	// lets the highs through, and 0 for none.
	side int8
	f    svf
}

// fxOf returns the distortion and the filter of drum d.
func fxOf(d *Drum) (fx drumFX) {
	if dr := clamp64(d.Drive, 0, 1); dr > 0 {
		fx.pre = float32(dbGain(dr * driveMost))
		fx.post = driveRef / softClip(driveRef*fx.pre)
	}
	switch v := clamp64(d.Filter, -1, 1); {
	case v < 0:
		fx.side = -1
		fx.f.set(float32(filterOpen*math.Pow(filterLow/float64(filterOpen), -v)), 0.3)
	case v > 0:
		fx.side = 1
		fx.f.set(float32(filterFloor*math.Pow(filterHigh/float64(filterFloor), v)), 0.3)
	}
	return fx
}

// on reports whether fx changes the sound.
func (fx *drumFX) on() bool { return fx.pre > 0 || fx.side != 0 }

// step returns x distorted and filtered.
func (fx *drumFX) step(x float32) float32 {
	if fx.pre > 0 {
		x = softClip(x*fx.pre) * fx.post
	}
	if fx.side != 0 {
		lp, _, hp := fx.f.step(x)
		if x = lp; fx.side > 0 {
			x = hp
		}
	}
	return x
}

// velOf is velocity vel, from 0 to 1, as drum d plays it.
func (d *Drum) velOf(vel float64) float64 {
	if d.Velocity == 0 || vel <= 0 {
		return vel
	}
	return math.Pow(vel, 1+clamp64(d.Velocity, -1, 1))
}
