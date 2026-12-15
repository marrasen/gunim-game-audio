package synth

import (
	"bytes"
	"math"
	"slices"
	"testing"

	"github.com/marrasen/gunim-game-audio/internal/sftest"
	"github.com/marrasen/gunim-game-audio/soundfont"
)

// drumFont registers a bank by name whose kit plays a noise on key 38
// that falls 30 dB in 200 ms, and ends after a second.
func drumFont(t *testing.T, name string) {
	t.Helper()
	noise := newRand(1)
	frames := make([]int16, 44100)
	for i := range frames {
		frames[i] = int16(20000 * float64(noise.bipolar()) * math.Pow(10, -30.0/20*float64(i)/(0.2*44100)))
	}
	f, err := soundfont.Read(bytes.NewReader(sftest.BuildDrum(frames)))
	if err != nil {
		t.Fatal(err)
	}
	RegisterSoundFont(name, f)
	t.Cleanup(func() { RegisterSoundFont(name, nil) })
}

// hitKit plays note 38 of a kit on bank name whose drum 38 is d, for a
// second, and returns its right channel.
func hitKit(t *testing.T, name string, d Drum) []float32 {
	t.Helper()
	in, err := NewInstrument(&Patch{SoundFont: name, Bank: DrumBank, Kit: map[string]Drum{"38": d}})
	if err != nil {
		t.Fatal(err)
	}
	in.NoteOn(1, 38, 1, 0)
	return hear(in, 1)
}

// fallTime is how long, in ms, x takes to fall 20 dB from its first
// 10 ms, by its level over 10 ms.
func fallTime(x []float32) int {
	const w = rate / 100
	first := rms(x[:w])
	for at := w; at+w <= len(x); at += w {
		if rms(x[at:at+w]) < first/10 {
			return at * 1000 / rate
		}
	}
	return len(x) * 1000 / rate
}

func TestDecayShortensAndStretchesABanksDrum(t *testing.T) {
	drumFont(t, "fontkit-decay")
	for _, c := range []struct {
		decay  float64
		lo, hi int
	}{{0, 110, 160}, {0.25, 20, 50}, {2, 220, 320}} {
		if ms := fallTime(hitKit(t, "fontkit-decay", Drum{Decay: c.decay})); ms < c.lo || ms > c.hi {
			t.Errorf("at Decay %g the drum falls 20 dB in %d ms, want %d to %d", c.decay, ms, c.lo, c.hi)
		}
	}
}

func TestABanksDrumTakesItsOtherSettings(t *testing.T) {
	drumFont(t, "fontkit-set")
	own := hitKit(t, "fontkit-set", Drum{})
	level := func(x []float32) float64 { return 20 * math.Log10(rms(x[:rate/10])/rms(own[:rate/10])) }
	if db := level(hitKit(t, "fontkit-set", Drum{Gain: 0.5})); math.Abs(db+6) > 0.5 {
		t.Errorf("at Gain 0.5 it plays %.1f dB, want -6", db)
	}
	// The bank pans it hard right, so a Pan of -1 puts it in the middle.
	if db := level(hitKit(t, "fontkit-set", Drum{Pan: -1})); math.Abs(db+3) > 0.5 {
		t.Errorf("moved from the right to the middle, its right side plays %.1f dB, want -3", db)
	}
	dark, bright := crossings(hitKit(t, "fontkit-set", Drum{Tone: -1})[:rate/10]), crossings(hitKit(t, "fontkit-set", Drum{Tone: 1})[:rate/10])
	if at := crossings(own[:rate/10]); dark >= at*3/4 || bright <= at {
		t.Errorf("it crosses zero %d times dark, %d as it is and %d bright", dark, at, bright)
	}
	strike := func(x []float32) float64 { return rms(x[:rate/500]) / rms(x[rate/20:rate/10]) }
	if soft, at := strike(hitKit(t, "fontkit-set", Drum{Click: -1})), strike(own); soft > at/2 {
		t.Errorf("with no click its strike stands %.1f times over its ring, and %.1f with its own", soft, at)
	}
}

// A kit's entry under a drum's name, as an editor that named drums so
// left in songs while a bank's kit read none, changes nothing.
func TestABanksKitReadsOnlyEntriesNamedByANote(t *testing.T) {
	drumFont(t, "fontkit-names")
	play := func(kit map[string]Drum) []float32 {
		in, err := NewInstrument(&Patch{SoundFont: "fontkit-names", Bank: DrumBank, Kit: kit})
		if err != nil {
			t.Fatal(err)
		}
		in.NoteOn(1, 38, 1, 0)
		return hear(in, 0.1)
	}
	if !slices.Equal(play(nil), play(map[string]Drum{"sn": {Type: "tr808snare", Decay: 0.25}})) {
		t.Error("an entry named sn changes the snare")
	}
}

func TestAnEnginesDrumPlaysInPlaceOfABanks(t *testing.T) {
	drumFont(t, "fontkit-type")
	kit := func(d Drum) *Instrument {
		in, err := NewInstrument(&Patch{SoundFont: "fontkit-type", Bank: DrumBank, Kit: map[string]Drum{"38": d}})
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	in := kit(Drum{Decay: 0.5})
	// The kit changes as it plays, as an edit on a bench changes it.
	if !in.Retune(kit(Drum{Type: "tr808snare"})) {
		t.Fatal("a kit does not take its own drum changed")
	}
	in.NoteOn(1, 38, 1, 0)
	if rms(hear(in, 0.1)) < 0.01 {
		t.Error("the 808's snare is silent")
	}
	if in.sf.vs[0].on {
		t.Error("the bank's snare plays with it")
	}
	if _, err := NewInstrument(&Patch{SoundFont: "fontkit-type", Bank: DrumBank, Kit: map[string]Drum{"38": {Type: "gong"}}}); err == nil {
		t.Error("a kit takes a drum of no type")
	}
}

func TestABanksKitPlaysItsChangesWithoutItsBank(t *testing.T) {
	p := &Patch{SoundFont: "no-such-bank", Bank: DrumBank, Kit: map[string]Drum{"38": {Decay: 0.5, Tune: 2}, "sn": {Type: "clap"}}}
	in, err := NewInstrument(p)
	if err != nil {
		t.Fatal(err)
	}
	own := GMKit(0).Kit["38"]
	if d := in.src.Kit["38"]; d.Type != own.Type || d.Tune != own.Tune+2 || d.Decay != 0.5*max(own.Decay, 1) {
		t.Errorf("the snare that stands in is %+v, from %+v", d, own)
	}
}

func TestAChangedKitsNotesAllocateNothing(t *testing.T) {
	drumFont(t, "fontkit-allocs")
	in, err := NewInstrument(&Patch{SoundFont: "fontkit-allocs", Bank: DrumBank,
		Kit: map[string]Drum{"38": {Decay: 0.5, Tone: 0.5, Click: 0.5}, "42": {Type: "mhat"}}})
	if err != nil {
		t.Fatal(err)
	}
	l, r := make([]float32, 256), make([]float32, 256)
	id := int32(0)
	if n := testing.AllocsPerRun(50, func() {
		id++
		in.NoteOn(id, float64(38+4*(id%2)), 0.8, 0)
		in.Render(l, r)
		in.NoteOff(id)
	}); n != 0 {
		t.Errorf("a block allocates %.1f times", n)
	}
}

func TestTheShapeOfABanksDrumIsItsRecordings(t *testing.T) {
	drumFont(t, "fontkit-shape")
	shape := func(d Drum) DrumShape {
		sh, err := KitShape(&Patch{SoundFont: "fontkit-shape", Bank: DrumBank, Kit: map[string]Drum{"38": d}}, 38, 1)
		if err != nil {
			t.Fatal(err)
		}
		return sh
	}
	// fall is when the body last stands a tenth of its highest.
	fall := func(sh DrumShape) int {
		top := slices.Max(sh.Body)
		for i := len(sh.Body); i > 0; i-- {
			if sh.Body[i-1] > top/10 {
				return i
			}
		}
		return 0
	}
	own, short := fall(shape(Drum{})), fall(shape(Drum{Decay: 0.25}))
	if own < 110 || own > 180 || short > own/2 {
		t.Errorf("the body falls in %d ms, and in %d at a quarter of its decay", own, short)
	}
	if sh := shape(Drum{Click: -1}); slices.Max(sh.Click) > 0.001 || sh.Reads != RecordedReads {
		t.Errorf("with no click it clicks %.3f, and reads %b", slices.Max(sh.Click), sh.Reads)
	}
	if sh := shape(Drum{Type: "tr808snare"}); sh.Reads != DrumReads(Drum{Type: "tr808snare"}, "38") {
		t.Errorf("the 808's snare in its place reads %b", sh.Reads)
	}
}

func TestAStretchedDrumThatHoldsItsLevelGetsNoLouder(t *testing.T) {
	// A tone that holds for half a second and then stops, as a whistle.
	frames := make([]int16, 44100)
	for i := range 22050 {
		frames[i] = int16(16000 * math.Sin(float64(i)/5))
	}
	f, err := soundfont.Read(bytes.NewReader(sftest.BuildDrum(frames)))
	if err != nil {
		t.Fatal(err)
	}
	RegisterSoundFont("fontkit-hold", f)
	t.Cleanup(func() { RegisterSoundFont("fontkit-hold", nil) })
	own, long := highest(hitKit(t, "fontkit-hold", Drum{})), highest(hitKit(t, "fontkit-hold", Drum{Decay: 4}))
	if long > own*1.02 {
		t.Errorf("at Decay 4 it peaks at %.3f, and at %.3f by itself", long, own)
	}
}

func TestAnEditReachesAModelledDrumStillRinging(t *testing.T) {
	drumFont(t, "fontkit-edit")
	kit := func(gain float64) *Instrument {
		in, err := NewInstrument(&Patch{SoundFont: "fontkit-edit", Bank: DrumBank, Kit: map[string]Drum{"38": {Type: "msnare", Gain: gain}}})
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	in := kit(1)
	in.NoteOn(1, 38, 1, 0)
	loud := highest(hear(in, 0.2))
	if !in.Retune(kit(0.05)) {
		t.Fatal("the kit does not take the edit")
	}
	in.NoteOn(2, 38, 1, 0)
	if soft := highest(hear(in, 0.2)); soft > loud/2 {
		t.Errorf("turned down to 0.05 it peaks at %.3f, and at %.3f before", soft, loud)
	}
}

func TestAClosedHatChokesAnOpenOneOfTheOtherKind(t *testing.T) {
	drumFont(t, "fontkit-hats")
	in, err := NewInstrument(&Patch{SoundFont: "fontkit-hats", Bank: DrumBank, Kit: map[string]Drum{"46": {Type: "mohat"}}})
	if err != nil {
		t.Fatal(err)
	}
	in.NoteOn(1, 46, 1, 0)
	hear(in, 0.05)
	in.NoteOn(2, 42, 1, 0)
	if in.hs.hs[0].choke == 0 {
		t.Error("the bank's closed hat lets the modelled open hat ring")
	}
	if tail := in.Tail(); tail < drumTail {
		t.Errorf("its tail is %.1f s, want %.1f for a modelled cymbal", tail, drumTail)
	}
}

// highest is how high x stands.
func highest(x []float32) float32 {
	return max(slices.Max(x), -slices.Min(x))
}
