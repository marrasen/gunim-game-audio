package synth

import (
	"math"
	"testing"
)

// madeKit plays a kit of the engine's drums whose note 38 is d at
// velocity vel, for a second.
func madeKit(t *testing.T, d Drum, vel float64) []float32 {
	t.Helper()
	in, err := NewInstrument(&Patch{Kind: "drums", Kit: map[string]Drum{"38": d}})
	if err != nil {
		t.Fatal(err)
	}
	in.NoteOn(1, 38, vel, 0)
	return hear(in, 1)
}

// bankKit plays d on a bank's recording, as madeKit plays the engine's.
func bankKit(t *testing.T, d Drum, vel float64) []float32 {
	t.Helper()
	in, err := NewInstrument(&Patch{SoundFont: t.Name(), Bank: DrumBank, Kit: map[string]Drum{"38": d}})
	if err != nil {
		t.Fatal(err)
	}
	in.NoteOn(1, 38, vel, 0)
	return hear(in, 1)
}

func TestADrumsFilterDriveAndVelocity(t *testing.T) {
	drumFont(t, t.Name())
	for _, c := range []struct {
		name string
		typ  string
		play func(*testing.T, Drum, float64) []float32
	}{{"made", "snare", madeKit}, {"recorded", "", bankKit}} {
		play := func(d Drum, vel float64) []float32 {
			d.Type = c.typ
			return c.play(t, d, vel)
		}
		own := play(Drum{}, 1)
		const head = rate / 10
		at := crossings(own[:head])
		low, high := crossings(play(Drum{Filter: -0.8}, 1)[:head]), crossings(play(Drum{Filter: 0.95}, 1)[:head])
		if low > at/2 || high <= at {
			t.Errorf("%s: it crosses zero %d times with its highs cut, %d by itself and %d with its lows cut", c.name, low, at, high)
		}
		// Distorted, the tail stands closer to the strike, and the whole ends in silence.
		driven := play(Drum{Drive: 1}, 1)
		tail := func(x []float32) float64 { return rms(x[head:2*head]) / rms(x[:head/5]) }
		if tail(driven) < 2*tail(own) {
			t.Errorf("%s: the tail is %.3f of the strike, and %.3f driven", c.name, tail(own), tail(driven))
		}
		if top, was := highest(driven), highest(own); top > was*2.5 {
			t.Errorf("%s: driven, it peaks at %.2f, and at %.2f by itself", c.name, top, was)
		}
		for i := 1; i+32 < len(driven); i++ {
			if highest(driven[i:i+32]) == 0 && math.Abs(float64(driven[i-1])) > 0.01 {
				t.Errorf("%s: driven, it stops dead at frame %d, from %.3f", c.name, i, driven[i-1])
				break
			}
		}
		soft := func(v float64) float64 {
			return rms(play(Drum{Velocity: v}, 0.5)[:head]) / rms(play(Drum{Velocity: v}, 1)[:head])
		}
		if flat, is, more := soft(-1), soft(0), soft(1); flat < 0.95 || is > 0.8 || more > is*0.8 {
			t.Errorf("%s: a soft hit plays at %.2f, %.2f and %.2f of a hard one at Velocity -1, 0 and 1", c.name, flat, is, more)
		}
	}
}

func TestARecordedDrumsPitchDives(t *testing.T) {
	drumFont(t, t.Name())
	sh, err := KitShape(&Patch{SoundFont: t.Name(), Bank: DrumBank, Kit: map[string]Drum{"38": {Sweep: 1, Tune: 12}}}, 38, 1)
	if err != nil {
		t.Fatal(err)
	}
	if a, b := sh.Pitch[0], sh.Pitch[len(sh.Pitch)-1]; math.Abs(float64(a)-4*RecordedHz) > 1 || b > 2.2*RecordedHz || b < 1.9*RecordedHz {
		t.Errorf("an octave up with a dive of one, its pitch runs from %.0f to %.0f Hz", a, b)
	}
	own, dives := bankKit(t, Drum{}, 1), bankKit(t, Drum{Sweep: 2}, 1)
	if a, b := crossings(own[:rate/50]), crossings(dives[:rate/50]); b <= a {
		t.Errorf("it crosses zero %d times as it is struck, and %d with a dive", a, b)
	}
}
