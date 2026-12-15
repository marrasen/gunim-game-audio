package synth

import (
	"cmp"
	"math"
	"strconv"
	"sync"

	"github.com/marrasen/gunim-game-audio/soundfont"
)

// A drum of any kit may play a recording from elsewhere, [Drum.From]: a
// drum of a SoundFont bank's kit, or a sample the program registers.

// DrumSource names the recording a drum plays: Sample, or else the drum
// on Note of the kit Bank and Program of SoundFont. The zero DrumSource
// names none.
type DrumSource struct {
	// SoundFont is a bank, by the name it is registered as.
	SoundFont string `json:",omitempty"`
	Bank      int    `json:",omitempty"`
	Program   int    `json:",omitempty"`
	Note      int    `json:",omitempty"`
	// Sample is a sample, by the name it is registered as. One that isn't
	// registered is silent.
	Sample string `json:",omitempty"`
	// Name is what the recording is called, for an editor to show.
	Name string `json:",omitempty"`
}

// Named reports whether s names a recording.
func (s DrumSource) Named() bool { return s.SoundFont != "" || s.Sample != "" }

// Recorded reports whether d plays the recording its From names: its
// Type, where it has one, plays in place of it.
func (d Drum) Recorded() bool { return d.Type == "" && d.From.Named() }

// Sample is a recording a drum can play, in mono or stereo.
type Sample struct{ sides []*soundfont.Sample }

// NewSample returns a sample of sides, one for mono or a left and a
// right, at rate frames a second. It copies them.
func NewSample(rate int, sides ...[]float32) *Sample {
	s := &Sample{}
	for _, side := range sides[:min(len(sides), 2)] {
		frames := make([]int16, len(side))
		for i, x := range side {
			frames[i] = int16(math.Round(float64(min(max(x, -1), 1)) * 32767))
		}
		smp := soundfont.NewSample(rate, frames)
		smp.Fall()
		s.sides = append(s.sides, smp)
	}
	return s
}

// samples are the samples registered, by name.
var samples sync.Map

// RegisterSample registers s by name, for drums that name it to play; nil
// unregisters it. A drum finds its sample as its kit is made.
func RegisterSample(name string, s *Sample) {
	if s == nil {
		samples.Delete(name)
		return
	}
	samples.Store(name, s)
}

// SampleNamed returns the sample registered by name, or nil.
func SampleNamed(name string) *Sample {
	v, _ := samples.Load(name)
	s, _ := v.(*Sample)
	return s
}

// The regions a Sample plays: the key it plays at its own pitch, and how
// long, in seconds, it takes to fall once let go, long enough to play to
// its end.
const (
	sampleKey     = 60
	sampleRelease = 1000
)

// appendRegions appends the regions s plays at velocity v127.
func (s *Sample) appendRegions(out []soundfont.Region, v127 int) []soundfont.Region {
	vel := float64(v127) / 127
	for i, side := range s.sides {
		// A full velocity plays the sample at its own level.
		r := soundfont.Region{Sample: side, Root: sampleKey, KeyTrack: 100, Gain: vel * vel / sfLevel,
			Vol: soundfont.Env{Sustain: 1, Release: sampleRelease}, Cutoff: 20000}
		if len(s.sides) == 2 {
			r.Pan = float64(2*i - 1)
		} else {
			r.Gain *= math.Sqrt2
		}
		out = append(out, r)
	}
	return out
}

// seconds is how long s lasts.
func (s *Sample) seconds() float64 {
	n := 0.0
	for _, side := range s.sides {
		n = max(n, float64(len(side.Frames()))/float64(max(side.Rate, 1)))
	}
	return n
}

// source is the recording a drum plays from elsewhere than its kit's
// bank: a sample, or the drum on key of the kit bank and prog of font.
// The zero source is silent.
type source struct {
	smp             *Sample
	font            *soundfont.Font
	bank, prog, key int
}

// sourced returns the drum named n that plays d, which names a recording.
// Where its bank is missing, General MIDI's own drum plays in its place.
func sourced(n string, d Drum) drum {
	dr := drum{Drum: d, name: n, kind: recorded, gain: float32(cmp.Or(d.Gain, 1)), prog: -1, src: &source{}}
	s := d.From
	if s.Sample != "" {
		dr.src.smp = SampleNamed(s.Sample)
		return dr
	}
	if f := SoundFontNamed(s.SoundFont); f != nil {
		*dr.src = source{font: f, bank: s.Bank, prog: s.Program, key: min(max(s.Note, 0), 127)}
		return dr
	}
	if own, ok := GMKit(s.Program & 127).Kit[strconv.Itoa(s.Note)]; ok {
		to := d.over(own)
		return drum{Drum: to, name: n, kind: drumTypes[to.Type], gain: float32(to.Gain), prog: -1}
	}
	return dr
}

// over returns the engine's drum own with the changes d makes to it.
func (d Drum) over(own Drum) Drum {
	own.Tune += d.Tune
	own.Decay = cmp.Or(own.Decay, 1) * cmp.Or(d.Decay, 1)
	own.Tone = clamp64(own.Tone+d.Tone, 0, 1)
	own.Gain = cmp.Or(own.Gain, 1) * cmp.Or(d.Gain, 1)
	own.Pan = clamp64(own.Pan+d.Pan, -1, 1)
	own.Click = clamp64(own.Click+d.Click, -1, 1)
	own.Sweep, own.SweepTime = cmp.Or(d.Sweep, own.Sweep), cmp.Or(d.SweepTime, own.SweepTime)
	own.Noise, own.Spread = cmp.Or(d.Noise, own.Noise), cmp.Or(d.Spread, own.Spread)
	own.Filter, own.Drive, own.Velocity = cmp.Or(d.Filter, own.Filter), cmp.Or(d.Drive, own.Drive), cmp.Or(d.Velocity, own.Velocity)
	return own
}

// regionsOf appends the regions drum d plays on note key at velocity
// v127, d nil for a bank's own, and returns the key they play at.
func (p *patch) regionsOf(out []soundfont.Region, d *drum, key, v127 int) (regions []soundfont.Region, at int) {
	switch {
	case d == nil || d.src == nil:
		if p.font == nil {
			return out, key
		}
		return p.font.AppendRegions(out, p.src.Bank, p.src.Program, key, v127), key
	case d.src.smp != nil:
		return d.src.smp.appendRegions(out, v127), sampleKey
	case d.src.font != nil:
		return d.src.font.AppendRegions(out, d.src.bank, d.src.prog, d.src.key, v127), d.src.key
	}
	return out, key
}

// recordings reports whether a drum of the engine's kit p plays a
// recording.
func (p *patch) recordings() bool {
	for _, d := range p.kit {
		if d.kind == recorded {
			return true
		}
	}
	return false
}

// ringTime is how long, in seconds, recorded drum d is taken to ring once
// let go.
func (d *drum) ringTime() float64 {
	t := fontTail * max(d.Decay, 1)
	if d.src != nil && d.src.smp != nil {
		t = max(t, d.src.smp.seconds()*math.Exp2(-clamp64(d.Tune, -tuneMost, 0)/12))
	}
	return t
}

// SourceShape returns the shape of drum d, which plays the recording its
// From names, struck at velocity vel, from 0 to 1. A drum whose recording
// is missing has an empty shape, or General MIDI's drum's.
func SourceShape(d Drum, vel float64) (DrumShape, error) {
	return shapeOn(&patch{}, sourced("shape", d), 0, vel)
}

// DrumLevel is how loud a drum of type typ, at a Gain of 1, plays in place
// of a recording in a bank's kit, against a kit of the engine's drums.
func DrumLevel(typ string) float64 { return cmp.Or(gmLevel[typ], 1) }
