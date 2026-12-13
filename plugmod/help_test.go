package plugmod

import (
	"strings"
	"testing"
)

// Every parameter of the LFO says what it does, in sentences, for its knob's tooltip and a screen reader.
func TestEveryParamSaysWhatItDoes(t *testing.T) {
	t.Parallel()
	for _, p := range Descriptor.Params {
		if p.Help == "" || !strings.HasSuffix(p.Help, ".") {
			t.Errorf("the LFO's %q says %q", p.Name, p.Help)
		}
	}
}
