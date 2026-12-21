package synth

import (
	"math"
	"testing"
)

// tone is a sound of a tone of hz that falls over a tenth of a second.
func tone(hz, secs float64) []float32 {
	x := make([]float32, int(secs*44100))
	for i := range x {
		at := float64(i) / 44100
		x[i] = float32(0.8 * math.Sin(2*math.Pi*hz*at) * math.Exp(-at/0.1))
	}
	return x
}

func TestADrumPlaysASampleInAnyKit(t *testing.T) {
	drumFont(t, t.Name())
	RegisterSample("own", NewSample(44100, tone(1000, 0.5)))
	t.Cleanup(func() { RegisterSample("own", nil) })
	d := Drum{From: DrumSource{Sample: "own"}}
	for _, c := range []struct {
		name string
		play func(*testing.T, Drum, float64) []float32
	}{{"made", madeKit}, {"recorded", bankKit}} {
		own := c.play(t, d, 1)
		if n := crossings(own[:rate/10]); n < 190 || n > 210 {
			t.Errorf("%s: a tone of 1000 Hz crosses zero %d times in 100 ms, want 200", c.name, n)
		}
		if top := highest(own); top < 0.7 || top > 0.85 {
			t.Errorf("%s: a sample that peaks at 0.8 plays at %.2f", c.name, top)
		}
		d := d
		d.Decay = 0.25
		if short := c.play(t, d, 1); rms(short[rate/10:rate/5]) > 0.2*rms(own[rate/10:rate/5]) {
			t.Errorf("%s: a quarter of its Decay leaves the sample ringing", c.name)
		}
		d.From.Sample = "gone"
		if gone := c.play(t, d, 1); highest(gone) != 0 {
			t.Errorf("%s: a sample that isn't there sounds", c.name)
		}
	}
}

func TestADrumPlaysAnotherKitsRecording(t *testing.T) {
	drumFont(t, t.Name())
	d := Drum{From: DrumSource{SoundFont: t.Name(), Bank: DrumBank, Note: 38}}
	own, made := bankKit(t, Drum{}, 1), madeKit(t, d, 1)
	if a, b := rms(own[:rate/10]), rms(made[:rate/10]); math.Abs(a-b) > 0.05*a {
		t.Errorf("the bank's snare plays at %.3f in its kit and at %.3f in another", a, b)
	}
	sh, err := SourceShape(d, 1)
	if err != nil || !sh.Relative || len(sh.Body) < 100 {
		t.Errorf("its shape lasts %d ms, relative %t: %v", len(sh.Body), sh.Relative, err)
	}
	// Without the bank, General MIDI's snare plays.
	d.From.SoundFont = "gone"
	if highest(madeKit(t, d, 1)) == 0 {
		t.Error("with its bank missing, the drum is silent")
	}
	if err := CheckPatch(&Patch{Kind: "drums", Kit: map[string]Drum{"38": d, "36": {From: DrumSource{Sample: "gone"}}}}); err != nil {
		t.Error(err)
	}
}

func TestASampledHatChokesAndPlaysIntoItsPart(t *testing.T) {
	RegisterSample("own", NewSample(44100, tone(1000, 0.5)))
	t.Cleanup(func() { RegisterSample("own", nil) })
	d := Drum{From: DrumSource{Sample: "own"}}
	kit := &Patch{Kind: "drums", Kit: map[string]Drum{"42": d, "46": d}}
	in, err := NewInstrument(kit)
	if err != nil {
		t.Fatal(err)
	}
	in.NoteOn(1, 46, 1, 0)
	var hat Part
	hat.L, hat.R = make([]float32, rate/20), make([]float32, rate/20)
	l, r := make([]float32, rate/20), make([]float32, rate/20)
	in.RenderParts(l, r, &[DrumParts]Part{HatPart: hat})
	if highest(l) != 0 || highest(hat.L) < 0.3 {
		t.Errorf("the hat peaks at %.2f in its own part and at %.2f in the main output", highest(hat.L), highest(l))
	}
	in.NoteOn(2, 42, 0, 0)
	if rest := hear(in, 0.2); rms(rest[rate/20:rate/10]) > 0.01 {
		t.Errorf("the open hat rings on at %.3f as the closed one is struck", rms(rest[rate/20:rate/10]))
	}
	if x, err := PreviewDrum(kit, "46", 0.1); err != nil || highest(x) < 0.3 {
		t.Errorf("its preview peaks at %.2f: %v", highest(x), err)
	}
}

func TestTuneMovesEveryDrumOfAMadeKit(t *testing.T) {
	RegisterSample("own", NewSample(44100, tone(1000, 0.5)))
	t.Cleanup(func() { RegisterSample("own", nil) })
	play := func(kit map[string]Drum, key, knob float64) []float32 {
		in, err := NewInstrument(&Patch{Kind: "drums", Kit: kit})
		if err != nil {
			t.Fatal(err)
		}
		in.SetKnobs(Knobs{Tune: knob})
		in.NoteOn(1, key, 1, 0)
		return hear(in, 0.1)
	}
	own := map[string]Drum{"38": {From: DrumSource{Sample: "own"}}}
	if n := crossings(play(own, 38, 12)); n < 390 || n > 410 {
		t.Errorf("a tone of 1000 Hz tuned up an octave crosses zero %d times in 100 ms, want 400", n)
	}
	tuned := play(map[string]Drum{"45": {Type: "tom", Tune: 5}}, 45, 0)
	turned := play(map[string]Drum{"45": {Type: "tom"}}, 45, 5)
	var off float64
	for i := range tuned {
		off += math.Abs(float64(tuned[i] - turned[i]))
	}
	if off /= float64(len(tuned)); off > 0.01*rms(tuned) {
		t.Errorf("a tom tuned up 5 semitones by the knob is %.4f away from one tuned by its own Tune", off)
	}
}

func TestASongsClosedHatChokesAnOpenHatOfAnotherSource(t *testing.T) {
	ring, still := make([]float32, 44100), make([]float32, 4410)
	for i := range ring {
		ring[i] = float32(0.5 * math.Sin(2*math.Pi*1000*float64(i)/44100))
	}
	RegisterSample("ring", NewSample(44100, ring))
	RegisterSample("still", NewSample(44100, still))
	t.Cleanup(func() { RegisterSample("ring", nil); RegisterSample("still", nil) })
	after := func(kit map[string]Drum, pattern string) float64 {
		s := &Song{BPM: 120, Patches: map[string]*Patch{"kit": {Kind: "drums", Kit: kit}},
			Tracks: []*Track{{Name: "kit", Tier: 1, Patch: "kit", Pattern: pattern}}}
		p := NewPlayer(s, 1)
		if err := p.Err(); err != nil {
			t.Fatal(err)
		}
		p.SetTier(1)
		buf := make([]float32, 2*rate*9/10)
		if _, err := p.Read(buf); err != nil {
			t.Fatal(err)
		}
		return rms(buf[2*rate*65/100:])
	}
	for _, c := range []struct {
		name string
		kit  map[string]Drum
	}{
		{"a recorded open hat", map[string]Drum{"oh": {From: DrumSource{Sample: "ring"}}}},
		{"the engine's open hat", map[string]Drum{"oh": {Decay: 3}, "hh": {From: DrumSource{Sample: "still"}}}},
	} {
		open, choked := after(c.kit, "oh ~ ~ ~"), after(c.kit, "oh hh ~ ~")
		if open < 0.01 || choked > open/10 {
			t.Errorf("%s rings at %.4f, and at %.4f after the closed hat", c.name, open, choked)
		}
	}
}
