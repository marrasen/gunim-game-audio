package synth

import (
	"math"
	"slices"
)

// metal are the frequencies of the six square waves a TR-808 sounds its
// hats and cymbals with, which clash into a metallic shimmer.
var metal = [6]float32{205.3, 304.4, 369.6, 522.7, 540, 800}

// timpaniPartials are a kettledrum's partials: each one's pitch, as a
// multiple of the note's, its level, and how long it rings, in seconds.
var timpaniPartials = [5][3]float32{{1, 1, 1.9}, {1.504, 0.55, 1.3}, {1.742, 0.35, 1.0}, {2, 0.25, 0.8}, {2.245, 0.15, 0.6}}

// hit is a drum sounding.
type hit struct {
	on   bool
	d    drum
	t    int64
	end  int64
	vel  float32
	pan  float32
	tune float32
	// pitch is a pitched drum's note, as a timpani's.
	pitch float32
	// dur is how long a riser or a down lasts, in frames.
	dur int64
	age uint64
	ph  [6]float32
	// env are the hit's envelopes, each falling from 1 by its mul every
	// frame: a multiply a frame in place of an exponential.
	env   [8]float32
	mul   [8]float32
	f1    svf
	hp    onePole
	noise *rng
	// fade falls from 1 once the hit is choked, as an open hat is by a
	// closed one.
	fade, choke float32
	// live says it plays a note of an Instrument's live part.
	live bool
	// sid is a SID drum's noise, and sidVol its level.
	sid    lfsr
	nes    nesNoise
	sidVol float32
	// part is the [DrumPart] an Instrument plays the hit into.
	part uint8
	// head is a modelled drum's head, cym a modelled cymbal, and cc a circuit-modelled drum's state.
	head membrane
	cym  plate
	cc   circuit
	// dp is how the drum's deep settings change the hit, and mf the
	// frequencies of its metal, spread as they say.
	dp deep
	mf [6]float32
	// fx is the drum's distortion and filter.
	fx drumFX
	// hz is the pitch it sounds at now, where it has one, for
	// [DrumShape] to follow.
	hz float32
}

// decay starts envelope i falling from 1 to 1/e over tau seconds.
func (h *hit) decay(i int, tau float32) {
	h.env[i] = 1
	h.mul[i] = float32(math.Exp(-1 / (float64(max(tau, 1e-4)) * rate)))
}

func (h *hit) start(d drum, vel, pan, pitch float32, dur int64, tune float32, age uint64) {
	*h = hit{on: true, d: d, vel: vel, pan: pan + float32(d.Pan), pitch: pitch, dur: dur, age: age, noise: h.noise, fade: 1, tune: tune}
	if h.noise == nil {
		h.noise = newRand(age*31 + 7)
	}
	h.dp = deepOf(&d, vel)
	h.fx = fxOf(&d.Drum)
	switch d.kind {
	case drCowbell, drTR808Cowbell:
		spreadOf(h.mf[:2], cowbellHz[:], h.dp.spread)
	case drMetal:
		spreadOf(h.mf[:], metalRatios[:], h.dp.spread)
	default:
		spreadOf(h.mf[:], metal[:], h.dp.spread)
	}
	tone := float32(d.Tone)
	decay := float32(d.Decay)
	if decay <= 0 {
		decay = 1
	}
	secs := func(s float32) int64 { return int64(s * rate) }
	switch d.kind {
	case drKick:
		h.decay(0, 0.032)
		h.decay(1, 0.38*decay)
		h.decay(2, 0.0018)
		h.end = secs(1.6 * decay)
	case drSnare:
		h.f1.set(1200+3800*tone, 0.15)
		h.decay(0, 0.07)
		h.decay(1, 0.17*decay)
		h.end = secs(0.9 * decay)
	case drClap:
		h.f1.set(1100+500*tone, 0.45)
		h.decay(0, 0.0045)
		h.decay(1, 0.16*decay)
		h.end = secs(0.9 * decay)
	case drHat, drOHat:
		h.f1.set(9500+2000*tone, 0.25)
		h.hp.set(7000)
		length := float32(0.042)
		if d.kind == drOHat {
			length = 0.36
		}
		h.decay(0, length*decay)
		h.end = secs(length * 7 * decay)
	case drRim:
		h.f1.set(1700, 0.75)
		h.decay(0, 0.011)
		h.end = secs(0.12)
	case drTom:
		h.decay(0, 0.05)
		h.decay(1, 0.32*decay)
		h.decay(2, 0.004)
		h.end = secs(1.6 * decay)
	case drCrash, drRide:
		h.f1.set(6000+3000*tone, 0.2)
		h.hp.set(4200)
		length := float32(1.1)
		if d.kind == drRide {
			length = 0.7
		}
		h.decay(0, length*decay)
		h.end = secs(length * 6 * decay)
	case drShaker:
		h.f1.set(6500+2500*tone, 0.35)
		h.decay(0, 0.045*decay)
		h.end = secs(0.4 * decay)
	case drSnap:
		h.f1.set(2200+800*tone, 0.6)
		h.decay(0, 0.028)
		h.decay(1, 0.0015)
		h.end = secs(0.25)
	case drTimpani:
		h.f1.set(700+900*tone, 0)
		for k, p := range timpaniPartials {
			h.decay(k, p[2]*decay)
		}
		h.decay(5, 0.08)
		h.decay(6, 0.012)
		h.end = secs(6 * decay)
	case drBoom:
		h.f1.set(1800, 0)
		h.decay(0, 0.12)
		h.decay(1, 1.1*decay)
		h.decay(2, 0.09)
		h.end = secs(6 * decay)
	case drSynTom:
		h.f1.set(1800+2400*tone, 0)
		h.decay(0, 0.16*decay)
		h.decay(1, 0.4*decay)
		h.decay(2, 0.05)
		h.decay(3, 0.0012)
		h.end = secs(2.4 * decay)
	case drCowbell:
		h.f1.set(2000+1200*tone, 0.4)
		h.decay(0, 0.009)
		h.decay(1, 0.075*decay)
		h.end = secs(0.6 * decay)
	case drKick909:
		h.decay(0, 0.011)
		h.decay(1, 0.12*decay)
		h.decay(2, 0.0015)
		h.f1.set(3500, 0.2)
		h.end = secs(1.4 * decay)
	case drMetal:
		for k, tau := range metalDecays {
			h.decay(k, tau*decay)
		}
		h.decay(6, 0.006)
		h.f1.set(3200+3000*tone, 0.4)
		h.end = secs(1.6 * decay)
	case drTambourine:
		h.f1.set(7500+2500*tone, 0.35)
		h.hp.set(5000)
		h.decay(0, 0.003)
		h.decay(1, 0.07*decay)
		h.end = secs(0.6 * decay)
	case drRiser, drDown:
		h.end = dur + secs(0.03)
	case drModalHat, drModalOHat, drModalCrash, drModalRide, drTR909Hat, drTR909OHat, drTR909Crash, drTR909Ride:
		h.cym.start(h, d.kind, exp2((float32(d.Tune)+tune)/12), tone, decay)
		h.end = secs(longest(d.kind) * 8 * decay)
	case drModalKick, drModalTom, drModalSnare:
		h.head.start(h, d.kind, exp2((float32(d.Tune)+tune)/12), tone, decay)
		hd := heads[d.kind]
		h.end = secs(max(hd.ring, hd.buzzRing, hd.slapRing) * 8 * decay)
	default:
		if isChipDrum(d.kind) {
			h.sid.reset()
			h.nes = nesNoise{}
			frames, fps := chipDrum(d.kind)
			h.end = int64(float32(len(frames))*decay*rate/fps) + secs(0.05)
		}
	}
	for i := range h.ph {
		h.ph[i] = float32(h.noise.float())
	}
	if isCircuit(d.kind) {
		h.circuitStart(exp2((float32(d.Tune)+tune)/12), tone, decay)
	}
	if dk := deepKinds[d.kind]; dk.reads&FieldSweepTime != 0 && !isModal(d.kind) {
		if st := sweepTime(&d.Drum); st != 1 {
			h.mul[dk.pe] = float32(math.Pow(float64(h.mul[dk.pe]), 1/float64(st)))
		}
	}
}

// cowbellHz are the two squares a TR-808's cowbell rings with.
var cowbellHz = [2]float32{540, 800}

// render adds the hit's sound to l and r. With carry it ends on the
// first control step's edge past its end, wherever the call's edges
// fall, so its sound is the same however finely it is rendered; else
// it ends as the call ends, as a song's player renders up to each note.
func (h *hit) render(l, r []float32, carry bool) {
	d := &h.d
	tune := exp2((float32(d.Tune) + h.tune) / 12)
	tone := float32(d.Tone)
	g := h.vel * d.gain
	pl, pr := panGains(h.pan)
	e := &h.env
	fx := h.fx.on()
	for i := range l {
		var s float32
		switch d.kind {
		case drKick:
			f := (46 + 110*e[0]*h.dp.sk) * tune
			h.hz = f
			h.ph[0] += f / rate
			if h.ph[0] >= 1 {
				h.ph[0]--
			}
			s = sin1(h.ph[0])*e[1]*h.dp.bm + h.noise.bipolar()*e[2]*(0.25+0.5*tone)*h.dp.cm
			s = softClip(s * 1.6)
		case drSnare:
			h.ph[0] += 185 * tune / rate
			h.ph[1] += 330 * tune / rate
			h.ph[0] -= float32(int(h.ph[0]))
			h.ph[1] -= float32(int(h.ph[1]))
			body := (sin1(h.ph[0]) + 0.6*sin1(h.ph[1])) * e[0] * 0.6
			_, _, hp := h.f1.step(h.noise.bipolar())
			s = body*h.dp.bm + hp*e[1]*0.85*h.dp.nm
		case drClap:
			// Four bursts a hundredth of a second apart, then the tail.
			if h.t < 4*clapGap && h.t%clapGap == 0 {
				e[0] = 1
			}
			a := e[0]
			if h.t >= 3*clapGap {
				a = max(a, 0.7*e[1])
			} else {
				h.env[1] = 1
			}
			_, bp, _ := h.f1.step(h.noise.bipolar())
			s = bp * a * 2.4
		case drHat, drOHat:
			m := h.metal(1.55 * tune)
			m = m/6*h.dp.bm + 0.35*h.noise.bipolar()*h.dp.nm
			_, bp, _ := h.f1.step(m)
			s = h.hp.hp(bp) * e[0] * 4
		case drRim:
			h.ph[0] += 1700 * tune / rate
			h.ph[0] -= float32(int(h.ph[0]))
			_, bp, _ := h.f1.step(h.noise.bipolar())
			s = (sin1(h.ph[0])*0.6*h.dp.bm + bp*h.dp.nm) * e[0]
		case drTom:
			f := 125 * tune * (1 + 0.55*e[0]*h.dp.sk)
			h.hz = f
			h.ph[0] += f / rate
			h.ph[0] -= float32(int(h.ph[0]))
			s = sin1(h.ph[0])*e[1]*h.dp.bm + h.noise.bipolar()*e[2]*0.2*h.dp.cm
			s = softClip(s * 1.3)
		case drCrash, drRide:
			m := h.metal(2.3 * tune)
			noise := float32(0.8)
			if d.kind == drRide {
				noise = 0.25
			}
			m = m/6*(1.2-noise)*h.dp.bm + noise*h.noise.bipolar()*h.dp.nm
			_, bp, _ := h.f1.step(m)
			s = h.hp.hp(bp+m*0.3) * e[0] * 2.6
		case drShaker:
			_, bp, _ := h.f1.step(h.noise.bipolar())
			a := e[0]
			if h.t < shakerRise {
				a = float32(h.t) / shakerRise
				h.env[0] = 1
			}
			s = bp * a * 1.6
		case drSnap:
			_, bp, _ := h.f1.step(h.noise.bipolar())
			s = bp*e[0]*2 + h.noise.bipolar()*e[1]*0.3
		case drTimpani:
			s = h.timpani(tune)
		case drBoom:
			f := (36 + 90*e[0]*h.dp.sk) * tune
			h.hz = f
			h.ph[0] += f / rate
			h.ph[0] -= float32(int(h.ph[0]))
			lp, _, _ := h.f1.step(h.noise.bipolar())
			s = sin1(h.ph[0])*e[1]*h.dp.bm + lp*e[2]*0.9*h.dp.nm
			s = softClip(s * 1.4)
		case drSynTom:
			// A Simmons SDS-V's tom: a triangle bending down from twice
			// its pitch, noise through a lowpass, and the stick's click.
			f := 110 * tune * (1 + e[0]*h.dp.sk)
			h.hz = f
			h.ph[0] += f / rate
			h.ph[0] -= float32(int(h.ph[0]))
			lp, _, _ := h.f1.step(h.noise.bipolar())
			s = (1-4*abs32(h.ph[0]-0.5))*e[1]*h.dp.bm + lp*e[2]*(0.4+0.6*tone)*h.dp.nm + h.noise.bipolar()*e[3]*0.5*h.dp.cm
			s = softClip(s * 1.4)
		case drCowbell:
			// A TR-808's cowbell: squares at 540 and 800 Hz, through a
			// bandpass, with a sharp strike and a short ring.
			var m float32
			for k, f := range h.mf[:2] {
				h.ph[k] += f * tune / rate
				h.ph[k] -= float32(int(h.ph[k]))
				if h.ph[k] < 0.5 {
					m++
				} else {
					m--
				}
			}
			_, bp, _ := h.f1.step(m * 0.5)
			s = (bp*1.6 + m*0.12) * (0.6*e[0] + 0.4*e[1])
		case drKick909:
			// A TR-909's kick: a sine falling fast from four times its
			// pitch, a little squared by its shaper, and the click of
			// its attack.
			f := 52 * tune * (1 + 3*e[0]*h.dp.sk)
			h.hz = f
			h.ph[0] += f / rate
			h.ph[0] -= float32(int(h.ph[0]))
			_, _, hp := h.f1.step(h.noise.bipolar())
			s = softClip(sin1(h.ph[0])*e[1]*1.8*h.dp.bm) + hp*e[2]*(0.4+0.5*tone)*h.dp.cm
		case drMetal:
			s = h.metalHit(tune, tone)
		case drTambourine:
			// A tambourine: its jingles clash three times a few
			// milliseconds apart as it is struck, then ring a moment,
			// bright metal and noise above 5 kHz.
			if h.t < 3*tambGap && h.t%tambGap == 0 {
				e[0] = 1
			}
			m := h.metal(4.2*tune)/6*h.dp.bm + 0.6*h.noise.bipolar()*h.dp.nm
			_, bp, _ := h.f1.step(m)
			s = h.hp.hp(bp) * (e[0] + 0.55*e[1]) * 3.2
		case drRiser, drDown:
			s = h.sweep(tone)
		case drModalKick, drModalTom, drModalSnare:
			if h.t%control == 0 && h.t > 0 {
				h.head.retune()
			}
			h.hz = h.head.hz[0] * h.head.up
			s = h.head.step(h.t, h.noise)
		case drModalHat, drModalOHat, drModalCrash, drModalRide, drTR909Hat, drTR909OHat, drTR909Crash, drTR909Ride:
			if h.t%control == 0 && h.t > 0 {
				h.cym.renorm()
			}
			s = h.cym.step(h.t, h.noise)
		default:
			if isCircuit(d.kind) {
				s = h.circuitStep(tune, tone)
			}
			if isChipDrum(d.kind) {
				dec := float32(d.Decay)
				if dec <= 0 {
					dec = 1
				}
				s = h.sidDrum(tune, max(dec, 0.1), tone)
			}
		}
		for k := range e {
			e[k] *= h.mul[k]
		}
		if h.t%control == 0 {
			// An envelope left to fall forever reaches the denormal
			// numbers, which the processor works on a hundred times
			// slower; past hearing, it stops at 0.
			for k := range e {
				if e[k] < 1e-7 {
					e[k] = 0
				}
			}
		}
		if h.choke > 0 {
			h.fade *= h.choke
		}
		if fx {
			s = h.fx.step(s)
		}
		s *= g * h.fade
		l[i] += s * pl
		r[i] += s * pr
		h.t++
		if carry && h.t%control == 0 && h.done() {
			h.on = false
			return
		}
	}
	if !carry && h.done() {
		h.on = false
	}
}

// restrike strikes the modelled drum of hit h again, as hard as vel says, as it rings, as the hit numbered age.
func (h *hit) restrike(vel float32, age uint64) {
	if vel <= 0 {
		return
	}
	if vel > h.vel {
		h.head.soften(h.vel / vel)
		h.vel = vel
	}
	decay := float32(h.d.Decay)
	if decay <= 0 {
		decay = 1
	}
	hd := heads[h.d.kind]
	h.head.strike(h, h.d.kind, float32(h.d.Tone), vel, vel/h.vel, h.t)
	h.end = max(h.end, h.t+int64(max(hd.ring, hd.buzzRing, hd.slapRing)*8*decay*rate))
	h.age = age
}

// done reports whether the hit has played to its end, faded out from a
// choke, or fallen silent. It starts a driven hit fading there, and
// reports it done once it has.
func (h *hit) done() bool {
	if h.fade < 1e-4 {
		return true
	}
	if h.t <= h.end && !h.silent() {
		return false
	}
	if h.fx.pre == 0 {
		return true
	}
	if h.choke == 0 {
		h.choke = driveFade
	}
	return false
}

// silent reports whether every envelope of the hit has fallen past
// hearing, -54 dB, so it can end before its time.
func (h *hit) silent() bool {
	if h.d.kind == drRiser || h.d.kind == drDown || isChipDrum(h.d.kind) || h.t < 4*clapGap {
		return false
	}
	if isModal(h.d.kind) {
		return h.head.quiet()
	}
	if isCymbal(h.d.kind) {
		return h.cym.quiet()
	}
	for k := range h.env {
		if h.mul[k] > 0 && h.env[k] > 0.002 {
			return false
		}
	}
	return true
}

const (
	tambGap    = rate * 6 / 1000
	clapGap    = rate * 105 / 10000
	shakerRise = rate * 12 / 1000
)

// metal steps the six squares at their frequencies times mul, and
// returns their sum, from -6 to 6.
func (h *hit) metal(mul float32) float32 {
	var m float32
	for k, f := range h.mf {
		h.ph[k] += f * mul / rate
		h.ph[k] -= float32(int(h.ph[k]))
		if h.ph[k] < 0.5 {
			m++
		} else {
			m--
		}
	}
	return m
}

// metalRatios are a struck bar's partials, as multiples of its lowest,
// metalLevels how loud each is, and metalDecays how long each rings, in
// seconds; the last two are a second piece, detuned against the first,
// which makes it clang.
var (
	metalRatios = [6]float32{1, 2.76, 5.40, 8.93, 1.47, 3.91}
	metalLevels = [6]float32{1, 0.7, 0.5, 0.35, 0.6, 0.4}
	metalDecays = [6]float32{0.5, 0.28, 0.16, 0.09, 0.35, 0.18}
)

// metalHit is a struck piece of metal, as industrial music bangs: a
// bar's partials, each dying at its own pace, against another's, and
// the strike's burst of noise.
func (h *hit) metalHit(tune, tone float32) float32 {
	f := 330 * tune
	var s float32
	for k, r := range h.mf {
		h.ph[k] += f * r / rate
		h.ph[k] -= float32(int(h.ph[k]))
		lv := metalLevels[k]
		if k == 2 || k == 3 || k == 5 {
			lv *= 0.5 + tone
		}
		s += sin1(h.ph[k]) * lv * h.env[k]
	}
	_, bp, _ := h.f1.step(h.noise.bipolar())
	return softClip((s*0.45*h.dp.bm + bp*h.env[6]*1.5*h.dp.cm) * 1.2)
}

// timpani is a kettledrum, tuned to its note: a membrane's partials,
// each dying at its own pace, the pitch sagging a little as the mallet
// lands, and the mallet's thud.
func (h *hit) timpani(tune float32) float32 {
	pitch := h.pitch
	if pitch == 0 {
		pitch = 41
	}
	f := float32(noteHz(float64(pitch))) * tune * (1 + 0.02*h.env[5])
	var s float32
	for k, p := range timpaniPartials {
		h.ph[k] += f * p[0] / rate
		h.ph[k] -= float32(int(h.ph[k]))
		s += sin1(h.ph[k]) * p[1] * h.env[k]
	}
	lp, _, _ := h.f1.step(h.noise.bipolar())
	s += lp * h.env[6] * 1.2
	return softClip(s*0.9) * min(float32(h.t)/(0.002*rate), 1)
}

// sweep is a riser, or a down: noise through a resonant filter and a
// tone, both sweeping up as the sound swells, or down as it fades, over
// the hit's length.
func (h *hit) sweep(tone float32) float32 {
	dur := float32(max(h.dur, 1))
	x := min(float32(h.t)/dur, 1)
	if h.d.kind == drDown {
		x = 1 - x
	}
	if h.t%control == 0 {
		h.f1.set(250*exp2(x*5.2), 0.55)
	}
	_, bp, _ := h.f1.step(h.noise.bipolar())
	f := 180 * exp2(x*3.2)
	h.ph[0] += f / rate
	h.ph[0] -= float32(int(h.ph[0]))
	h.ph[1] += f * 1.007 / rate
	h.ph[1] -= float32(int(h.ph[1]))
	saw := (2*h.ph[0] - 1 + 2*h.ph[1] - 1) * 0.25
	a := x * x
	if h.d.kind == drDown {
		a = x * x * x
	}
	// A quick fade at the end, so it stops without a click.
	if left := dur - float32(h.t); left < 0.03*rate {
		a *= max(left/(0.03*rate), 0)
	}
	return (bp*1.8 + saw*(0.15+0.6*tone)) * a
}

// chokes are the open hats each closed hat chokes, by kind.
var chokes = map[int][]int{
	drHat: {drOHat, drModalOHat}, drModalHat: {drOHat, drModalOHat}, drTR808Hat: {drTR808OHat}, drTR909Hat: {drTR909OHat},
}

// hits are a track's drums sounding.
type hits struct {
	hs  []hit
	age uint64
	// seed, where set, starts the next hit's random numbers afresh.
	seed uint64
	// live says the next hit is of an Instrument's live part: it
	// restrikes and chokes only the hits of its own part. It is taken
	// with the hit.
	live bool
}

func newHits(n int) *hits { return &hits{hs: make([]hit, n)} }

// seedAll gives each hit its random numbers, as its first hit in a song
// has them, so a hit takes nothing new as it starts.
func (hh *hits) seedAll() {
	for i := range hh.hs {
		hh.hs[i].noise = newRand(uint64(i+1)*31 + 7)
	}
}

// play sounds drum d, and returns the hit that sounds it. A closed hat
// chokes an open one, and a modelled drum still ringing is struck again;
// one whose settings have changed since rings out beside the new hit.
func (hh *hits) play(d drum, vel, pan, pitch float32, dur int64, tune float32) *hit {
	hh.age++
	vel = float32(d.velOf(float64(vel)))
	live := hh.live
	hh.live = false
	if isModal(d.kind) {
		for i := range hh.hs {
			if h := &hh.hs[i]; h.on && h.live == live && h.d == d && h.tune == tune && h.fade == 1 {
				hh.seeded(h)
				h.restrike(vel, hh.age)
				return h
			}
		}
	}
	if open, ok := chokes[d.kind]; ok {
		for i := range hh.hs {
			if k := hh.hs[i].d.kind; hh.hs[i].on && hh.hs[i].live == live && slices.Contains(open, k) {
				hh.hs[i].choke = 0.997
			}
		}
	}
	best := 0
	for i := range hh.hs {
		if !hh.hs[i].on {
			best = i
			break
		}
		if hh.hs[i].age < hh.hs[best].age {
			best = i
		}
	}
	hh.seeded(&hh.hs[best])
	hh.hs[best].start(d, vel, pan, pitch, dur, tune, hh.age)
	return &hh.hs[best]
}

// seeded starts h's random numbers afresh from the seed set for the hit
// to come, if one is, and takes it.
func (hh *hits) seeded(h *hit) {
	if hh.seed != 0 && h.noise != nil {
		h.noise.seed(hh.seed)
	}
	hh.seed = 0
}

// render adds the hits' sound to l and r, each ending as carry says,
// as [hit.render] does, and reports whether any sounded.
func (hh *hits) render(l, r []float32, carry bool) bool {
	sounding := false
	for i := range hh.hs {
		if hh.hs[i].on {
			hh.hs[i].render(l, r, carry)
			sounding = true
		}
	}
	return sounding
}

// renderParts adds each hit to the part it plays into, as parts has
// room for it, or else to l and r, each ending as carry says, as
// [hit.render] does.
func (hh *hits) renderParts(l, r []float32, parts *[DrumParts]Part, carry bool) {
	for i := range hh.hs {
		h := &hh.hs[i]
		if !h.on {
			continue
		}
		if p := &parts[h.part]; p.L != nil {
			h.render(p.L, p.R, carry)
		} else {
			h.render(l, r, carry)
		}
	}
}
