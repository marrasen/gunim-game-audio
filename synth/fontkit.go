package synth

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/marrasen/gunim-game-audio/soundfont"
)

// A bank's kit plays the bank's recorded drums. Its patch's Kit changes
// them, each by an entry named by the drum's note, as "38": Tune, Decay,
// Tone, Gain, Pan, Sweep, SweepTime, Click, Filter, Drive and Velocity
// change the recording, and Type plays one of the engine's drums in its
// place. Entries under other names play
// nothing, and a drum with no entry plays as the bank has it.

// recorded is the kind of a drum a bank's recording plays.
const recorded = -1

// RecordedReads are the deep settings a bank's recorded drum reads.
const RecordedReads = FieldSweep | FieldSweepTime | FieldClick

// RecordedHz is the pitch a Relative [DrumShape] gives a sound at its own
// pitch.
const RecordedHz = 200

// RecordedKit reports whether p plays the drum kit of a SoundFont bank,
// on the bank's recordings where the bank is registered.
func (p *Patch) RecordedKit() bool {
	return p.SoundFont != "" && p.Kind == "" && len(p.Osc) == 0 && p.Noise == 0 && (p.Bank == DrumBank || p.FontKit)
}

// noteOf returns the note name names, as 38 for "38", and whether it
// names one.
func noteOf(name string) (int, bool) {
	k, err := strconv.Atoi(name)
	return k, err == nil && k >= 0 && k < 128 && strconv.Itoa(k) == name
}

// fontKit returns the drums a bank's kit changes, by note, or nil where
// p is no such kit or changes none. name names p in an error.
func (p *Patch) fontKit(name string) (*[128]*drum, error) {
	if !p.RecordedKit() {
		return nil, nil
	}
	var out *[128]*drum
	for n, d := range p.Kit {
		key, ok := noteOf(n)
		if !ok {
			continue
		}
		if d.Recorded() {
			if out == nil {
				out = new([128]*drum)
			}
			dr := sourced(n, d)
			out[key] = &dr
			continue
		}
		dr := &drum{Drum: d, name: n, kind: recorded, gain: 1, key: key, prog: -1}
		if d.Type != "" {
			if dr.kind, ok = drumTypes[d.Type]; !ok {
				return nil, fmt.Errorf("synth: patch %s has drum %s of type %q, which is none of %s", name, n, d.Type, strings.Join(sortedKeys(drumTypes), ", "))
			}
			dr.Tone = max(d.Tone, 0)
			dr.gain = float32(cmp.Or(gmLevel[d.Type], 1))
		}
		if d.Gain != 0 {
			dr.gain *= float32(d.Gain)
		}
		if out == nil {
			out = new([128]*drum)
		}
		out[key] = dr
	}
	return out, nil
}

// standIn returns General MIDI's kit of p's program, which plays for a
// bank's kit whose bank is missing, with the changes p's Kit makes.
func (p *Patch) standIn() *Patch {
	gm := GMKit(p.Program & 127)
	for n, d := range p.Kit {
		if _, ok := noteOf(n); !ok {
			continue
		}
		if d.Recorded() {
			gm.Kit[n] = d
			continue
		}
		to, ok := gm.Kit[n]
		switch {
		case d.Type != "":
			to = Drum{Type: d.Type, Gain: gmLevel[d.Type]}
		case !ok:
			continue
		}
		gm.Kit[n] = d.over(to)
	}
	return gm
}

// fontDrum returns the drum p's Kit has on note key, or nil for none.
func (p *patch) fontDrum(key int) *drum {
	if p.fontKit == nil {
		return nil
	}
	return p.fontKit[key]
}

// gainOf is the level recorded drum d plays at before its own Gain: the
// patch's, which sets its bank's, and 1 for a recording from elsewhere.
func (p *patch) gainOf(d *drum) float32 {
	if d != nil && d.src != nil {
		return 1
	}
	return p.gain
}

// plays returns drum d where one of the engine's plays in place of the
// bank's, or nil.
func (d *drum) plays() *drum {
	if d == nil || d.kind == recorded {
		return nil
	}
	return d
}

// elsewhere reports whether d plays a recording from elsewhere than its
// kit's bank.
func (d *drum) elsewhere() bool { return d != nil && d.src != nil }

// note returns the note d is struck on: the number its kit names it by,
// or General MIDI's note for its name, or else its key.
func (d *drum) note() int {
	if k, err := strconv.Atoi(d.name); err == nil {
		return k
	}
	return cmp.Or(fontKeys[d.name], d.key)
}

// chokeOpen chokes the open hat of a bank's kit that sounds in one part,
// as the closed hat or the pedal, the drum on note key, is struck: one of
// the engine's in hs, or, where the drum struck is the engine's, the
// bank's in sf, as where either hat's recording is from elsewhere. The
// bank's own hats choke each other by their class.
func chokeOpen(hs *hits, sf *sfVoices, key int, d *drum, live bool) {
	if key != 42 && key != 44 {
		return
	}
	if hs != nil {
		for i := range hs.hs {
			if h := &hs.hs[i]; h.on && h.live == live && h.d.note() == 46 {
				h.choke = 0.997
			}
		}
	}
	other := d.plays() != nil || d.elsewhere()
	for i := range sf.vs {
		if v := &sf.vs[i]; v.on && v.livePart == live && v.struck == 46 && (other || v.elsewhere) {
			v.choke()
		}
	}
}

// mixedKit reports whether one of the engine's drums plays in place of
// one of the bank's.
func (p *patch) mixedKit() bool {
	if p.fontKit == nil {
		return false
	}
	for _, d := range p.fontKit {
		if d.plays() != nil {
			return true
		}
	}
	return false
}

// How a recorded drum's settings change its sound.
const (
	// tonePivot and darkPivot are the pitches, in Hz, over which Tone
	// turns a recording up, as far as toneUp decibels, and down, as far as
	// toneDown.
	tonePivot, toneUp   = 2500, 12
	darkPivot, toneDown = 1000, 30
	// strikeFall is how long, in seconds, the strike that Click turns
	// takes to fall to 1/e.
	strikeFall = 0.008
	// ringMost is the most Decay turns the end of a ring up, in decibels,
	// and ringFade how long, in seconds, the end of the sample then fades.
	ringMost = 30
	ringFade = 0.02
	// diveFall is how long, in seconds, the dive of Sweep takes to fall to
	// 1/e, at a SweepTime of 1.
	diveFall = 0.04
	// tuneMost is the most semitones Tune moves a recording.
	tuneMost = 48
)

// sfShape is how a recorded drum's settings change a voice's sound.
type sfShape struct {
	on bool
	// fall is how much faster than its own the sound falls, in nepers a
	// frame of its sample, under 0 for slower, from frame peak on, and
	// onset the frame it is struck at.
	fall        float64
	peak, onset float64
	// own is how the sample falls by itself, of frames frames.
	own    soundfont.Fall
	frames int
	// body and strike are the levels of its body and of its strike.
	body, strike float64
	// shelf is the level of what lies over the Tone's pivot, lowA the
	// coefficient of the filter that parts it, and low that filter's
	// state.
	shelf, lowA, low float32
	// dive is how many semitones over its own pitch the sound starts, and
	// diveBy how long that takes to fall to 1/e, in seconds.
	dive, diveBy float64
	// fade says it fades as its sample ends.
	fade bool
	// fx is its distortion and filter, and by the level that goes into
	// them, as gain had it last.
	fx drumFX
	by float32
}

// diveAt is how many semitones over its own pitch the sound is t seconds
// after it starts.
func (s *sfShape) diveAt(t float64) float64 {
	if s.dive == 0 {
		return 0
	}
	return s.dive * math.Exp(-t/s.diveBy)
}

// diveOf returns how many semitones over its own pitch recorded drum d
// starts, and how long that takes to fall to 1/e, in seconds.
func (d *Drum) diveOf() (semis, by float64) {
	return 12 * clamp64(d.Sweep, -2, 2), diveFall * float64(sweepTime(d))
}

// shape has the voice play recorded drum d's settings.
func (v *sfVoice) shape(d *drum) {
	v.fine += clamp64(d.Tune, -tuneMost, tuneMost)
	v.gainBy *= float64(d.gain)
	v.sh = sfShape{on: true, body: 1, strike: 1, shelf: 1, fx: fxOf(&d.Drum), by: 1}
	s := &v.sh
	s.dive, s.diveBy = d.diveOf()
	if d.Click != 0 {
		s.strike = float64(clickMul(d.Click))
	}
	if d.mute&partBody != 0 {
		s.body = 0
	}
	if d.mute&partClick != 0 {
		s.strike = 0
	}
	k := d.Decay
	if k <= 0 {
		k = 1
	}
	if k != 1 || s.strike != s.body || s.fx.pre > 0 {
		s.own, s.frames = v.r.Sample.Fall(), len(v.frames)
		s.peak, s.onset = float64(s.own.Peak), float64(s.own.Onset)
	}
	if k != 1 {
		vol := &v.reg.Vol
		vol.Hold *= k
		vol.Decay *= k
		vol.Release *= k
		if v.loopB == 0 {
			s.fall = s.own.Rate * (1/k - 1)
		}
	}
	if h := s.own.Height; s.fx.pre > 0 && h > 0 {
		// A quiet recording distorts as much as a loud one.
		s.fx.pre *= driveRef / h
		s.fx.post *= h / driveRef
	}
	s.fade = v.loopB == 0 && (s.fall < 0 || s.fx.pre > 0)
	if t := clamp64(d.Tone, -1, 1); t != 0 {
		pivot, db := float64(tonePivot), t*toneUp
		if t < 0 {
			pivot, db = darkPivot, t*toneDown
		}
		s.shelf = float32(math.Pow(10, db/20))
		s.lowA = float32(1 - math.Exp(-2*math.Pi*pivot/rate))
	}
}

// gain is the level the shape gives the sound at frame pos of a sample
// that ends at end, which plays step frames a frame.
func (s *sfShape) gain(pos, end, step float64) float64 {
	g := s.body
	if s.strike != s.body {
		w := 1.0
		if pos > s.onset {
			w = math.Exp(-(pos - s.onset) / (strikeFall * rate * step))
		}
		g += (s.strike - s.body) * w
	}
	if s.fall != 0 && pos > s.peak {
		by := min(math.Exp(-s.fall*(pos-s.peak)), math.Pow(10, ringMost/20.0))
		if s.fall < 0 {
			// The ring stands no higher than the sample's peak.
			by = min(by, 1/max(s.own.LevelAt(pos, s.frames), 1e-6))
		}
		g *= by
	}
	if s.fade {
		g *= min(max((end-pos)/(ringFade*rate*step), 0), 1)
	}
	return g
}

// tone returns x with the shape's Tone.
func (s *sfShape) tone(x float32) float32 {
	if s.shelf == 1 {
		return x
	}
	s.low += (x - s.low) * s.lowA
	return s.low + (x-s.low)*s.shelf
}

// KitShape returns the shape of the drum that p, a SoundFont bank's kit,
// plays on note key, struck at velocity vel, from 0 to 1, and held: the
// bank's recording as p's Kit changes it, the drum that plays in its
// place, or General MIDI's where the bank is missing. A key that plays
// nothing has an empty shape. It costs as much as [ShapeOf].
func KitShape(p *Patch, key int, vel float64) (DrumShape, error) {
	if !p.RecordedKit() {
		return DrumShape{}, errors.New("synth: the patch plays no bank's kit")
	}
	if key < 0 || key > 127 {
		return DrumShape{}, fmt.Errorf("synth: there is no note %d", key)
	}
	f := SoundFontNamed(p.SoundFont)
	if f == nil {
		n := strconv.Itoa(key)
		d, ok := p.standIn().Kit[n]
		if !ok {
			return DrumShape{}, nil
		}
		return ShapeOf(d, n, vel)
	}
	kit, err := p.fontKit("shape")
	if err != nil {
		return DrumShape{}, err
	}
	d := drum{kind: recorded, gain: 1}
	if kit != nil && kit[key] != nil {
		d = *kit[key]
	}
	return shapeOn(&patch{src: p, font: f}, d, key, vel)
}

// shapeOn returns the shape of drum d, as [KitShape] does, played on note
// key of patch p.
func shapeOn(p *patch, d drum, key int, vel float64) (DrumShape, error) {
	if d.plays() != nil {
		dr := d.Drum
		dr.Gain = float64(d.gain)
		return ShapeOf(dr, d.name, vel)
	}
	v127 := vel127(d.velOf(min(max(vel, 0.01), 1)))
	follow := func(mute partMask) []float32 {
		dr := d
		dr.mute = mute
		regions, at := p.regionsOf(nil, &dr, key, v127)
		return fontPeaks(regions, &dr, at, v127)
	}
	sh := DrumShape{Reads: RecordedReads, Relative: true, Body: follow(partClick), Click: follow(partBody)}
	sh.Noise = make([]float32, len(sh.Body))
	sh.Pitch = make([]float32, len(sh.Body))
	var s sfShape
	s.dive, s.diveBy = d.diveOf()
	for i := range sh.Pitch {
		sh.Pitch[i] = float32(RecordedHz * math.Exp2((clamp64(d.Tune, -tuneMost, tuneMost)+s.diveAt(float64(i)/1000))/12))
	}
	return sh, nil
}

// fontPeaks returns the peak of each millisecond of recorded drum d,
// played on regions, for as long as it sounds, up to shapeMax seconds.
func fontPeaks(regions []soundfont.Region, d *drum, key, v127 int) []float32 {
	vv := newSFVoices(max(len(regions), 1))
	for i := range regions {
		v := vv.play(&regions[i], key, v127, 0)
		v.shape(d)
		v.panL, v.panR = panGains(min(max(float32(regions[i].Pan+d.Pan), -1), 1))
	}
	const ms = rate / 1000
	l, r := make([]float32, ms), make([]float32, ms)
	var out []float32
	for len(out) < shapeMax*1000 {
		clear(l)
		clear(r)
		if !vv.render(l, r, 0) {
			break
		}
		var p float32
		for i := range l {
			p = max(p, abs32(l[i]), abs32(r[i]))
		}
		out = append(out, p)
	}
	return out
}

// vel127 is vel, from 0 to 1, as a bank takes it, from 1 to 127.
func vel127(vel float64) int { return min(max(int(vel*127+0.5), 1), 127) }
