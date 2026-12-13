package plugsynth

import (
	"strings"
	"testing"

	"github.com/marrasen/gunim-game-audio/synth"
)

// Every parameter of the synth, and every knob of the patch editor, says what it does, in sentences, for its
// tooltip and a screen reader.
func TestEveryKnobSaysWhatItDoes(t *testing.T) {
	t.Parallel()
	says := func(what, help string) {
		t.Helper()
		if help == "" || !strings.HasSuffix(help, ".") {
			t.Errorf("%s says %q", what, help)
		}
	}
	for _, p := range Descriptor.Params {
		says("the parameter "+p.Name, p.Help)
	}
	p, h := newSynth(t)
	for _, pt := range []*synth.Patch{
		{Osc: []synth.Osc{{Wave: "fm"}, {Wave: "pulse"}}, Filter: synth.Filter{Type: "lp", Cutoff: 2000},
			Amp: synth.Env{Attack: 0.01, Decay: 0.2, Sustain: 0.5, Release: 0.2},
			LFO: []synth.LFO{{To: "pitch", Wave: "sine", Hz: 5, Depth: 0.2}}, Chip: &synth.Chip{Levels: 16, Hz: 60},
			Arpeggio: &synth.Arpeggio{Steps: []int{0, 4, 7}, Hz: 50}},
		{Kind: "pluck", Amp: synth.Env{Release: 0.2}},
		{Kind: "drums", Kit: map[string]synth.Drum{"bd": {}, "sn": {}, "mtl": {}}},
		{SoundFont: "missing"},
	} {
		if err := p.SetState(State{Name: "test", Patch: pt}.Encode()); err != nil {
			t.Fatal(err)
		}
		e := newPatchEditor(p, h, nil)
		n := 0
		for _, c := range e.flow.cards {
			for _, k := range c.Knobs {
				n++
				says(c.Name+"'s knob "+k.Param().Name, k.Param().Help)
			}
		}
		if n == 0 {
			t.Errorf("the editor of a %q patch has no knobs", pt.Kind)
		}
	}
}
