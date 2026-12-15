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
	// Rate is how fast it falls from its peak, in nepers a frame: its
	// level is multiplied by e to the -Rate each frame, on the whole.
	Rate float64
}

// fall is a Fall worked out, kept without a lock or an allocation.
type fall struct {
	done        atomic.Bool
	onset, peak atomic.Int64
	rate        atomic.Uint64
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
		return Fall{Onset: int(f.onset.Load()), Peak: int(f.peak.Load()), Rate: math.Float64frombits(f.rate.Load())}
	}
	if !s.done.Load() {
		return Fall{}
	}
	fl := fallOf(s.frames)
	s.fall.onset.Store(int64(fl.Onset))
	s.fall.peak.Store(int64(fl.Peak))
	s.fall.rate.Store(math.Float64bits(fl.Rate))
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
	return fl
}
