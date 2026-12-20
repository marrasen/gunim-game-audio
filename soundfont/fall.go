package soundfont

import (
	"math"
	"sync/atomic"
)

// A Fall is how a sample's sound dies away, as a drum struck does.
type Fall struct {
	// Onset is the frame it is struck at, the first a quarter as high as
	// its highest, and Peak its highest.
	Onset, Peak int
	// Height is how high its peak stands, 1 for full scale.
	Height float32
	// Rate is how fast it falls from its peak, in nepers a frame: its
	// level is multiplied by e to the -Rate each frame, on the whole.
	Rate float64
	// Levels are how high it stands from its peak to its end, as parts of
	// its peak, at [FallSteps] even steps and the start: no frame stands
	// over the straight line between the two round it.
	Levels [FallSteps + 1]float32
}

// FallSteps is how many steps a [Fall]'s Levels have.
const FallSteps = 32

// LevelAt returns how high a sample of n frames stands at frame pos after its peak, by its Levels.
func (f *Fall) LevelAt(pos float64, n int) float64 {
	x := (pos - float64(f.Peak)) / float64(max(n-f.Peak, 1)) * FallSteps
	i := min(max(int(x), 0), FallSteps-1)
	a, b := float64(f.Levels[i]), float64(f.Levels[i+1])
	return a + (b-a)*min(max(x-float64(i), 0), 1)
}

// fall is a Fall worked out, kept without a lock or an allocation.
type fall struct {
	done        atomic.Bool
	onset, peak atomic.Int64
	rate        atomic.Uint64
	height      atomic.Uint32
	levels      [FallSteps + 1]atomic.Uint32
}

// fallDB is how far, in decibels, the sound left falls over the time
// [Sample.Fall] measures.
const fallDB = 30

// Fall returns how the sample's sound dies away: the rate it takes for
// what is left of its energy to fall 30 dB. The first call reads the
// whole sample. It waits for nothing: a sample another goroutine is
// decoding has none yet.
func (s *Sample) Fall() Fall {
	if f := &s.fall; f.done.Load() {
		fl := Fall{Onset: int(f.onset.Load()), Peak: int(f.peak.Load()), Rate: math.Float64frombits(f.rate.Load()),
			Height: math.Float32frombits(f.height.Load())}
		for i := range fl.Levels {
			fl.Levels[i] = math.Float32frombits(f.levels[i].Load())
		}
		return fl
	}
	if !s.done.Load() {
		return Fall{}
	}
	fl := fallOf(s.frames)
	s.fall.onset.Store(int64(fl.Onset))
	s.fall.peak.Store(int64(fl.Peak))
	s.fall.rate.Store(math.Float64bits(fl.Rate))
	s.fall.height.Store(math.Float32bits(fl.Height))
	for i, l := range fl.Levels {
		s.fall.levels[i].Store(math.Float32bits(l))
	}
	s.fall.done.Store(true)
	return fl
}

// fallOf is how the sound in frames dies away.
func fallOf(frames []int16) Fall {
	var fl Fall
	var total, highest int64
	for i, x := range frames {
		v := int64(x)
		total += v * v
		if v = max(v, -v); v > highest {
			highest, fl.Peak = v, i
		}
	}
	if highest == 0 {
		return fl
	}
	fl.Height = float32(highest) / 32768
	for i, x := range frames {
		if v := int64(x); 4*max(v, -v) >= highest {
			fl.Onset = i
			break
		}
	}
	left := int64(float64(total) * math.Pow(10, -fallDB/10.0))
	end := len(frames)
	for sum := int64(0); end > fl.Peak; end-- {
		v := int64(frames[end-1])
		if sum += v * v; sum > left {
			break
		}
	}
	fl.Rate = fallDB / 20.0 * math.Ln10 / float64(max(end-fl.Peak, 64))
	var steps [FallSteps]float32
	for i, x := range frames[fl.Peak:] {
		v := int64(x)
		at := i * FallSteps / (len(frames) - fl.Peak)
		steps[at] = max(steps[at], float32(max(v, -v))/float32(highest))
	}
	for i := range fl.Levels {
		fl.Levels[i] = max(steps[max(i-1, 0)], steps[min(i, FallSteps-1)])
	}
	return fl
}

// NewSample returns a sample of frames, at rate frames a second, that
// belongs to no bank. It keeps frames.
func NewSample(rate int, frames []int16) *Sample {
	s := &Sample{Rate: rate, End: len(frames), frames: frames}
	s.done.Store(true)
	return s
}
