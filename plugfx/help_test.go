package plugfx

import (
	"strings"
	"testing"

	"github.com/marrasen/gunim/audio/plug"
)

// Every parameter of each effect says what it does, in sentences, for its knob's tooltip and a screen reader.
func TestEveryParamSaysWhatItDoes(t *testing.T) {
	t.Parallel()
	for _, d := range []*plug.Descriptor{&ReverbDescriptor, &DelayDescriptor, &ColourDescriptor} {
		for _, p := range d.Params {
			if p.Help == "" || !strings.HasSuffix(p.Help, ".") {
				t.Errorf("%s's %q says %q", d.Name, p.Name, p.Help)
			}
		}
	}
}
