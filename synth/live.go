package synth

import (
	"math"
	"strconv"

	"github.com/marrasen/gunim-game-audio/soundfont"
)

// Rate is the sample rate the engine runs at, in frames a second.
const Rate = rate

// An Instrument plays a patch live, note by note, as a keyboard plays a
// synth: a note sounds from its NoteOn until its NoteOff, and then rings
// out through its release. Each note has an ID of its own while it
// sounds, which its NoteOff and its Bend name, and a group, its lane:
// each group has a sustain pedal, which holds only that group's notes.
//
// It plays synth, pluck and drums patches on the same voices a song's
// tracks play, so a patch sounds alike in both, and a patch of a
// SoundFont bank on the bank's samples, where the bank is registered. A drums patch plays its
// kit by General MIDI's drum notes: a note plays the kit's drum named by
// its number, as GMKit's are, or else the first drum of its role the
// kit lists, as bd, bd9, sbd or nbd on 36, or else the built-in drum of
// that role, as bd. So the TR-909's bd9 and the Commodore 64's sbd play
// on 36, as a song's pattern plays them by name. Its notes ring out by
// themselves, so a NoteOff, a Bend and the pedal leave them be.
//
// It plays two parts, each its own stream of notes: the song's, by
// NoteOn and its kin, and the live part, the keys a player plays, by
// LiveNoteOn and its kin. Each part keeps its own notes, IDs, pedals and
// mono line, so a pedal or a bend of one never touches the other's notes.
// Both parts take their voices from one pool, by the patch's usual
// stealing rule, except that a mono patch plays each part on a voice of
// its own. [Instrument.RenderSplit] plays the live part's notes into room
// of their own.
//
// Its methods run on one goroutine at a time, as a plugin's processor
// runs on the audio thread; none of them allocates, locks or waits.
type Instrument struct {
	// orig is the patch as given, src the patch as the knobs turn it,
	// and p it compiled, playing src.
	orig *Patch
	src  Patch
	p    *patch
	// level is the Gain knob's, as a factor, and k the knobs as last
	// set.
	level float32
	k     Knobs
	// vowels counts the notes struck with no turn of their own, for a
	// patch's Vowels to sing in turn: the song's, then the live part's.
	vowels [2]int
	vs     *voices
	hs     *hits
	ctx    renderCtx
	// sf are a SoundFont patch's voices, and regions the regions a note
	// plays, kept from note to note; notes counts the notes struck, to
	// tell the voices of each apart.
	sf      *sfVoices
	regions []soundfont.Region
	notes   uint64
	// kit is a drums patch's drums, by note.
	kit [128]*drum
	// held are the notes sounding by their IDs, the oldest first, n of
	// them.
	held [maxLive]liveNote
	n    int
	// pedals are the groups' sustain pedals, as last moved.
	pedals [maxPedals]pedal
}

// The most notes an Instrument keeps by their IDs, and the most groups
// whose pedals it keeps. Past maxLive, a new note lets the oldest go.
const (
	maxLive   = 128
	maxPedals = 32
)

// liveNote is a note an Instrument plays, by its ID, on the voice that
// plays it, until its NoteOff, or its group's pedal's lift.
type liveNote struct {
	id, group int32
	v         *voice
	// age is the voice's age, as it took the note; for a SoundFont
	// patch's note, the note its voices play, as they count it.
	age uint64
	// n is the note as struck, bend how far it is bent, and mod, press
	// and timbre its controllers, for a mono patch to go back to it.
	n                        note
	bend, mod, press, timbre float32
	// turn is the note's turn, as NoteOnTurn took it.
	turn int64
	// sustained says its NoteOff came while the pedal held it.
	sustained bool
	// live says it is a note of the live part.
	live bool
}

// pedal is a group's sustain pedal.
type pedal struct {
	group int32
	used  bool
	down  bool
	// live says it is the live part's pedal of the group.
	live bool
}

// Knobs turn an Instrument's patch as it plays, from how the patch is
// made: their zero value leaves it as it is. A drums patch takes only
// Gain. A SoundFont patch takes Gain, Pan and Tune, and the filter's
// Cutoff and the envelope's knobs on its notes to come.
type Knobs struct {
	// Cutoff moves the filter's cutoff, in octaves, and Res adds to its
	// resonance, from -1 to 1. Env adds to how many octaves the filter's
	// envelope opens it by.
	Cutoff, Res, Env float64
	// Attack, Decay and Release stretch the envelope's attack, decay
	// and release by that many octaves: 1 doubles them. Sustain adds to
	// its sustain, from -1 to 1.
	Attack, Decay, Sustain, Release float64
	// Gain turns the sound up, in decibels, and Pan moves it between
	// the speakers, from -1 to 1.
	Gain, Pan float64
	// Drive and Noise add to the patch's drive and noise, from -1 to 1.
	Drive, Noise float64
	// Tune moves every note by semitones; Width adds to a pulse's
	// width, from -0.5 to 0.5; and FM turns an fm wave's index up by
	// octaves, or down below 0.
	Tune, Width, FM float64
	// LFORate speeds the LFOs up by octaves, or slows them below 0, and
	// LFODepth adds to their depth, by a part of it: -1 stills them, 1
	// doubles them.
	LFORate, LFODepth float64
	// Vowel, where set, is the vowel every note sings, a, e, i, o or u,
	// in place of the patch's.
	Vowel byte
	// Mod and Pressure stand for a mod wheel and a key's pressure on
	// every note, from 0 to 1, on top of each note's own.
	Mod, Pressure float64
}

// NewInstrument returns an instrument that plays p. A patch of a
// SoundFont bank plays the bank's samples, where it is registered, and
// else, as a song does where the bank is missing, the engine's own
// instruments. A kit of the engine's drums named to play on a bank plays
// the engine's drums.
func NewInstrument(p *Patch) (*Instrument, error) {
	src := *p
	sampled := src.Kind == "" && len(src.Osc) == 0 && src.Noise == 0 && p.SoundFont != ""
	if !sampled || SoundFontNamed(p.SoundFont) == nil {
		src.SoundFont = ""
		if sampled {
			gm := GMPatch(p.Program & 127)
			if p.Bank == DrumBank || p.FontKit {
				gm = p.standIn()
			}
			if p.Gain != 0 {
				gm.Gain *= p.Gain
			}
			src = *gm
		}
	}
	in := &Instrument{orig: &src, src: src, level: 1}
	c, err := in.src.compile("instrument")
	if err != nil {
		return nil, err
	}
	in.p = c
	mod, press := in.src.Responses()
	c.live = &liveCtl{lfoRate: 1, lfoDepth: 1, modR: mod, pressR: press, timbR: in.src.TimbreResponse()}
	in.ctx = renderCtx{beatHz: 2, carry: true, l: make([]float32, control), r: make([]float32, control)}
	if c.kind == kindFont {
		// A note may play a region for each side, and a layer or two:
		// room for them all, and for the notes ringing out.
		in.readyFont()
		if c.mixedKit() {
			in.hs = newHits(16)
			in.hs.seedAll()
		}
		return in, nil
	}
	if c.kind == kindDrums {
		in.hs = newHits(c.poly)
		// Each hit's noise is seeded now, so a note takes nothing new as
		// it starts, as a song's track seeds its first hit's, by the
		// hit's count from 1: a drum's first hit sounds as its first in
		// a song does.
		in.hs.seedAll()
		if c.recordings() {
			in.readyFont()
		}
		for key := range in.kit {
			if name := kitDrum(in.src.Kit, key); name != "" {
				d := c.kit[name]
				in.kit[key] = &d
			}
		}
		return in, nil
	}
	// A mono patch keeps a voice for each part, so each plays its own
	// line and glides from its own note before.
	n := c.poly
	if n == 1 {
		n = 2
	}
	in.vs = newVoices(n, 1)
	// Each voice gets what it plays with now, so a note takes nothing new
	// as it starts.
	for _, v := range in.vs.vs {
		v.lfoP = make([]float32, len(c.lfo))
		v.lfoR = make([]float32, len(c.lfo))
		if c.kind == kindPluck {
			v.str = make([]float32, pluckFrame)
		}
	}
	return in, nil
}

// readyFont makes the voices that play a bank's regions, and room for a
// note's.
func (in *Instrument) readyFont() {
	in.sf = newSFVoices(2 * max(in.p.poly, 16))
	in.sf.live = true
	in.regions = make([]soundfont.Region, 0, 16)
}

// gmDrumNames are the drums General MIDI's notes play, by the names a
// kit has them by: each note's role, as the kick on 36, in the names of
// every drum that plays it, the built-in drum's first. A kit of SID
// drums names its kick sbd, a TR-909's kit bd9, a Simmons kit its toms
// syn1, the highest, to syn3.
var gmDrumNames = [128][]string{
	35: kicks, 36: kicks, 37: rims, 38: snares, 39: claps, 40: snares,
	41: lowToms, 42: hats, 43: lowToms, 44: hats, 45: midToms, 46: openHats,
	47: midToms, 48: highToms, 49: crashes, 50: highToms, 51: rides, 52: crashes,
	53: {"rd", "ride", "mtl", "metal", "nclk"}, 54: {"tamb", "tambourine"}, 55: crashes,
	56: {"cb", "cowbell", "tr8cb"}, 57: crashes, 59: rides, 62: {"tr8hc"}, 63: {"tr8mc"}, 64: {"tr8lc"},
	69: shakers, 70: {"tr8ma", "maracas", "sh", "shaker"}, 75: {"tr8cl", "clave", "claves"}, 82: shakers,
}

// The names of the drums of each role, for gmDrumNames.
var (
	kicks    = []string{"bd", "kick", "bd9", "kick909", "sbd", "nbd", "mbd", "tr8bd", "tr9bd", "sdsbd"}
	snares   = []string{"sn", "snare", "ssn", "nsn", "msn", "tr8sn", "tr9sn", "sdssn"}
	claps    = []string{"cp", "clap", "scp", "ncp", "tr8cp", "tr9cp"}
	rims     = []string{"rim", "tr8rs", "tr9rs"}
	hats     = []string{"hh", "hat", "shh", "nhh", "mhh", "tr8hh", "tr9hh"}
	openHats = []string{"oh", "ohat", "soh", "noh", "moh", "tr8oh", "tr9oh"}
	lowToms  = []string{"lt", "syn3", "stom", "ntom", "mlt", "tr8lt", "tr9lt", "sdslt"}
	midToms  = []string{"mt", "tom", "syn2", "stom", "ntom", "mmt", "tr8mt", "tr9mt", "sdsmt"}
	highToms = []string{"ht", "syn1", "stom", "ntom", "mht", "tr8ht", "tr9ht", "sdsht"}
	crashes  = []string{"cr", "crash", "mcr", "tr8cy", "tr9cr"}
	rides    = []string{"rd", "ride", "mrd", "tr9rd"}
	shakers  = []string{"sh", "shaker", "tr8ma"}
)

// kitDrum returns the name of the drum General MIDI's note key plays in
// a kit that lists kit: the drum named by the note's number, or the first
// of the note's names the kit lists, or the first of them, built in; or
// "" for a note that plays none.
func kitDrum(kit map[string]Drum, key int) string {
	if n := strconv.Itoa(key); hasDrum(kit, n) {
		return n
	}
	names := gmDrumNames[key]
	for _, n := range names {
		if hasDrum(kit, n) {
			return n
		}
	}
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

// hasDrum reports whether kit lists a drum named name.
func hasDrum(kit map[string]Drum, name string) bool {
	_, ok := kit[name]
	return ok
}

// NoteOn starts note id at pitch, a MIDI note number, fractional where
// it falls between two, at velocity vel, from 0 to 1, in group. An id
// still held is let go first. It counts the note's turn itself, as
// NoteOnTurn does for a turn of 0.
func (in *Instrument) NoteOn(id int32, pitch, vel float64, group int32) {
	in.NoteOnTurn(id, pitch, vel, group, 0)
}

// NoteOnTurn is NoteOn for a note whose turn the host counts: its place
// among the notes of its lane, from 1 at the start of the music, as
// [plug.Event]'s Turn. A patch's Vowels sing by it, the vowel at turn
// less 1, round, so a note sings the same vowel however playing
// reaches it. A turn of 0 counts the notes struck since the last
// Silence instead, as for notes played live.
func (in *Instrument) NoteOnTurn(id int32, pitch, vel float64, group int32, turn int64) {
	in.NoteOnSeeded(id, pitch, vel, group, turn, 0)
}

// NoteOnSeeded is NoteOnTurn for a note whose random numbers start from
// seed: the phases its oscillators start at, its drift, its noise. A note
// struck with a seed sounds the same whichever notes were struck before
// it and have rung out, so taking one note out of a song leaves the
// sound of those after it as it was. A seed of 0 goes on from the
// numbers the voice stands at, as for notes played live.
func (in *Instrument) NoteOnSeeded(id int32, pitch, vel float64, group int32, turn int64, seed uint64) {
	in.noteOn(id, pitch, vel, group, turn, seed, false)
}

// LiveNoteOn starts note id of the live part, as NoteOn does for the
// song's: its ID is the live part's own, apart from the song's IDs, and
// its group's pedal is the live part's.
func (in *Instrument) LiveNoteOn(id int32, pitch, vel float64, group int32) {
	in.noteOn(id, pitch, vel, group, 0, 0, true)
}

// noteOn starts a note of the part live says, as NoteOnSeeded does.
func (in *Instrument) noteOn(id int32, pitch, vel float64, group int32, turn int64, seed uint64, live bool) {
	vel = min(max(vel, 0), 1)
	if i := in.find(id, live); i >= 0 {
		in.let(i)
	}
	if in.n == maxLive {
		in.let(in.oldest(live))
	}
	n := note{pitch: float32(pitch), vel: float32(vel), res: -1, seed: seed}
	if vs := in.p.vowels; len(vs) > 0 {
		part := partOf(live)
		i := in.vowels[part]
		if turn > 0 {
			i = int((turn - 1) % int64(len(vs)))
		} else {
			in.vowels[part]++
		}
		n.vowel = vs[i%len(vs)]
	}
	var v *voice
	age := uint64(0)
	switch in.p.kind {
	case kindFont:
		in.notes++
		age = in.notes
		in.playFont(age, pitch, vel, seed, live)
	case kindDrums:
		// A drum rings out by itself; the note is kept, voiceless, for
		// Pass to hand on.
		if key := int(math.Round(pitch)); key >= 0 && key <= 127 && in.kit[key] != nil {
			d := in.kit[key]
			if in.sf != nil {
				chokeOpen(in.hs, in.sf, key, d, live)
			}
			if d.kind == recorded {
				in.notes++
				age = in.notes
				in.playRecording(d, key, age, pitch, vel, live)
				break
			}
			in.hs.seed, in.hs.live = seed, live
			h := in.hs.play(*d, float32(vel), 0, float32(pitch), rate/2, in.p.live.tune)
			h.part, h.live = drumParts[key], live
		}
	default:
		v = in.voice(n, live)
		age = v.age
	}
	in.held[in.n] = liveNote{id: id, group: group, v: v, age: age, n: n, turn: turn, live: live}
	in.n++
}

// oldest returns where the oldest note held of the part live says is,
// for a new note of that part to let go once maxLive are held: so a busy
// song never lets go of a key the player holds. Where the part holds
// none, it is the oldest of all.
func (in *Instrument) oldest(live bool) int {
	for i := range in.n {
		if in.held[i].live == live {
			return i
		}
	}
	return 0
}

// partOf returns the place of the part live says among two: 0 for the
// song's, 1 for the live part.
func partOf(live bool) int {
	if live {
		return 1
	}
	return 0
}

// voice gives n to a voice of the part live says, and returns it: from
// the pool, or a mono patch's voice of that part.
func (in *Instrument) voice(n note, live bool) *voice {
	if in.p.poly == 1 && live {
		vv := in.vs
		vv.age++
		v := vv.vs[1]
		v.start(in.p, n, vv.age)
		v.live = true
		return v
	}
	v := in.vs.play(in.p, n)
	v.live = live
	return v
}

// SetOffline says the instrument renders offline, as for an export,
// where a block may take as long as it needs: a note of a SoundFont
// bank waits for its samples where another goroutine is decoding them,
// as it may not on an audio thread, where it plays without them.
func (in *Instrument) SetOffline(on bool) {
	if in.sf != nil {
		in.sf.live = !on
	}
}

// playFont plays a SoundFont patch's note at pitch and velocity vel,
// from 0 to 1, as note: each region the bank plays for it, through the
// knobs as they stand, or the engine's drum a kit has in its place,
// whose random numbers start from seed.
func (in *Instrument) playFont(note uint64, pitch, vel float64, seed uint64, live bool) {
	key := int(math.Round(pitch))
	if key < 0 || key > 127 {
		return
	}
	d := in.p.fontDrum(key)
	chokeOpen(in.hs, in.sf, key, d, live)
	if e := d.plays(); e != nil {
		in.hs.seed, in.hs.live = seed, live
		h := in.hs.play(*e, float32(vel), float32(in.k.Pan), float32(pitch), rate/2, in.p.live.tune)
		h.part, h.live = drumParts[key], live
		return
	}
	in.playRecording(d, key, note, pitch, vel, live)
}

// playRecording plays the recording note key has, at pitch and velocity
// vel, as note: recorded drum d's, as its settings change it, or where d
// is nil the bank's own.
func (in *Instrument) playRecording(d *drum, key int, note uint64, pitch, vel float64, live bool) {
	if d != nil {
		vel = d.velOf(vel)
	}
	v127, k := vel127(vel), &in.k
	var at int
	in.regions, at = in.p.regionsOf(in.regions[:0], d, key, v127)
	for i := range in.regions {
		in.sf.part = live
		v := in.sf.play(&in.regions[i], at, v127, 0)
		v.note, v.livePart, v.struck, v.elsewhere = note, live, key, d.elsewhere()
		v.fine = pitch - float64(key)
		v.gainBy = float64(in.p.gainOf(d))
		reg := &v.reg
		if k.Attack != 0 || k.Decay != 0 || k.Release != 0 {
			reg.Vol.Attack *= math.Exp2(k.Attack)
			reg.Vol.Decay *= math.Exp2(k.Decay)
			reg.Vol.Release *= math.Exp2(k.Release)
		}
		reg.Vol.Sustain = min(max(reg.Vol.Sustain+k.Sustain, 0), 1)
		if k.Cutoff != 0 {
			reg.Cutoff = min(max(reg.Cutoff*math.Exp2(k.Cutoff), 20), 20000)
			v.filtered = lowestCutoff(reg) < sfFilterTop
		}
		pan := reg.Pan + k.Pan
		if d != nil {
			v.shape(d)
			pan += d.Pan
		}
		l, r := panGains(min(max(float32(pan), -1), 1))
		v.panL, v.panR = l, r
	}
}

// fontVoices calls fn with each voice that plays note, of a SoundFont
// patch's.
func (in *Instrument) fontVoices(note uint64, fn func(v *sfVoice)) {
	if in.sf == nil || note == 0 {
		return
	}
	for i := range in.sf.vs {
		if v := &in.sf.vs[i]; v.on && v.note == note {
			fn(v)
		}
	}
}

// Fade moves note id's level, a factor on its sound from 1 as it starts,
// to level in a straight line over frames of the engine's frames, or at
// once for none: for a swell into a note, or a fade out of one. A drums
// patch's notes ring at their own level.
func (in *Instrument) Fade(id int32, level float64, frames int) {
	i := in.find(id, false)
	if i < 0 {
		return
	}
	if h := &in.held[i]; h.v != nil && h.v.on && h.v.age == h.age {
		h.v.fade(float32(level), frames)
	}
}

// NoteOff lets note id go: it rings out through its release, or on
// while its group's pedal is down, until the pedal lifts.
func (in *Instrument) NoteOff(id int32) { in.noteOff(id, false) }

// LiveNoteOff lets note id of the live part go, as NoteOff does for the
// song's, held by the live part's pedal alone.
func (in *Instrument) LiveNoteOff(id int32) { in.noteOff(id, true) }

// noteOff lets note id of the part live says go, as NoteOff does.
func (in *Instrument) noteOff(id int32, live bool) {
	i := in.find(id, live)
	if i < 0 {
		return
	}
	if in.pedalDown(in.held[i].group, live) {
		in.held[i].sustained = true
		return
	}
	if in.p.poly == 1 && in.back(i) {
		return
	}
	in.let(i)
}

// back hands a mono patch's voice, playing the note held at i, back to
// the last note struck before it that is still held, as a mono synth
// does, and forgets the note at i. It reports whether there was one.
func (in *Instrument) back(i int) bool {
	h := &in.held[i]
	if h.v == nil || !h.v.on || h.v.age != h.age {
		return false
	}
	j := -1
	for k := in.n - 1; k >= 0 && j < 0; k-- {
		if k != i && !in.held[k].sustained && in.held[k].live == h.live {
			j = k
		}
	}
	if j < 0 {
		return false
	}
	to := &in.held[j]
	v := in.voice(to.n, to.live)
	v.bend, v.mod, v.press, v.timbre = to.bend, to.mod, to.press, to.timbre
	to.v, to.age = v, v.age
	copy(in.held[i:in.n], in.held[i+1:in.n])
	in.n--
	return true
}

// Bend bends note id by semis semitones from its pitch, up, or down
// below 0, from now on: the note held, or else the last of that ID the
// pedal holds after its NoteOff.
func (in *Instrument) Bend(id int32, semis float64) { in.bend(id, semis, false) }

// LiveBend bends note id of the live part, as Bend does the song's.
func (in *Instrument) LiveBend(id int32, semis float64) { in.bend(id, semis, true) }

// bend bends note id of the part live says, as Bend does.
func (in *Instrument) bend(id int32, semis float64, live bool) {
	if h := in.control(id, live); h != nil {
		h.bend = float32(semis)
		if h.v != nil && h.v.on && h.v.age == h.age {
			h.v.bend = h.bend
		}
		in.fontVoices(h.age, func(v *sfVoice) { v.bend = semis })
	}
}

// Mod moves note id's mod wheel to value, from 0 to 1, from now on, as
// Bend finds the note; the patch answers it as its Mod says.
func (in *Instrument) Mod(id int32, value float64) { in.mod(id, value, false) }

// LiveMod moves the mod wheel of note id of the live part, as Mod does
// the song's.
func (in *Instrument) LiveMod(id int32, value float64) { in.mod(id, value, true) }

// mod moves the mod wheel of note id of the part live says, as Mod does.
func (in *Instrument) mod(id int32, value float64, live bool) {
	if h := in.control(id, live); h != nil {
		h.mod = float32(min(max(value, 0), 1))
		if h.v != nil && h.v.on && h.v.age == h.age {
			h.v.mod = h.mod
		}
	}
}

// Pressure moves note id's pressure, how hard its key is pressed, to
// value, from 0 to 1, from now on, as Bend finds the note; the patch
// answers it as its Pressure says.
func (in *Instrument) Pressure(id int32, value float64) { in.pressure(id, value, false) }

// LivePressure moves the pressure of note id of the live part, as
// Pressure does the song's.
func (in *Instrument) LivePressure(id int32, value float64) { in.pressure(id, value, true) }

// pressure moves the pressure of note id of the part live says, as
// Pressure does.
func (in *Instrument) pressure(id int32, value float64, live bool) {
	if h := in.control(id, live); h != nil {
		h.press = float32(min(max(value, 0), 1))
		if h.v != nil && h.v.on && h.v.age == h.age {
			h.v.press = h.press
		}
	}
}

// Timbre moves note id's timbre, MPE's CC74, to value, from 0 to 1, from now on, as Bend finds the note; the
// patch answers it as its TimbreResponse says.
func (in *Instrument) Timbre(id int32, value float64) { in.timbre(id, value, false) }

// LiveTimbre moves the timbre of note id of the live part, as Timbre does the song's.
func (in *Instrument) LiveTimbre(id int32, value float64) { in.timbre(id, value, true) }

// timbre moves the timbre of note id of the part live says, as Timbre does.
func (in *Instrument) timbre(id int32, value float64, live bool) {
	if h := in.control(id, live); h != nil {
		h.timbre = float32(min(max(value, 0), 1))
		if h.v != nil && h.v.on && h.v.age == h.age {
			h.v.timbre = h.timbre
		}
	}
}

// control returns note id, for its controllers to move: the note held,
// or else the last of that ID the pedal holds after its NoteOff; nil
// for none.
func (in *Instrument) control(id int32, live bool) *liveNote {
	i := in.find(id, live)
	for j := in.n - 1; i < 0 && j >= 0; j-- {
		if in.held[j].id == id && in.held[j].live == live {
			i = j
		}
	}
	if i < 0 {
		return nil
	}
	return &in.held[i]
}

// Pedal moves group's sustain pedal to value, from 0, up, to 1, down; it
// is down from a half. As it lifts, the notes it held are let go.
func (in *Instrument) Pedal(group int32, value float64) { in.pedal(group, value, false) }

// LivePedal moves group's sustain pedal of the live part, as Pedal does
// the song's: it holds only the live part's notes.
func (in *Instrument) LivePedal(group int32, value float64) { in.pedal(group, value, true) }

// pedal moves group's pedal of the part live says, as Pedal does.
func (in *Instrument) pedal(group int32, value float64, live bool) {
	down := value >= 0.5
	free := -1
	for i := range in.pedals {
		pd := &in.pedals[i]
		switch {
		case pd.used && pd.group == group && pd.live == live:
			if pd.down && !down {
				in.lift(group, live)
			}
			pd.down = down
			return
		case free < 0 && (!pd.used || !pd.down):
			free = i
		}
	}
	if down && free >= 0 {
		in.pedals[free] = pedal{group: group, used: true, down: true, live: live}
	}
}

// pedalDown reports whether group's pedal is down.
func (in *Instrument) pedalDown(group int32, live bool) bool {
	for i := range in.pedals {
		if pd := &in.pedals[i]; pd.used && pd.group == group && pd.live == live {
			return pd.down
		}
	}
	return false
}

// lift lets go of the notes of group of the part live says that the
// pedal held.
func (in *Instrument) lift(group int32, live bool) {
	for i := 0; i < in.n; {
		if h := &in.held[i]; h.group == group && h.sustained && h.live == live {
			in.let(i)
			continue
		}
		i++
	}
}

// find returns where note id of the part live says is held, or -1. A
// note the pedal holds after its NoteOff has given its ID up, for a new
// note to take.
func (in *Instrument) find(id int32, live bool) int {
	for i := range in.n {
		if in.held[i].id == id && !in.held[i].sustained && in.held[i].live == live {
			return i
		}
	}
	return -1
}

// let lets go of the note held at i, unless its voice has been taken for
// another, and forgets it.
func (in *Instrument) let(i int) {
	if h := &in.held[i]; h.v != nil && h.v.on && h.v.age == h.age {
		h.v.release()
	} else if in.sf != nil {
		in.fontVoices(h.age, (*sfVoice).release)
	}
	copy(in.held[i:in.n], in.held[i+1:in.n])
	in.n--
}

// SetKnobs turns the patch by k, the notes sounding as well as those to
// come.
func (in *Instrument) SetKnobs(k Knobs) {
	in.k = k
	o := in.orig
	cut := o.Filter.Cutoff
	if cut <= 0 {
		cut = 20000
	}
	in.src.Filter.Cutoff = min(max(cut*math.Exp2(k.Cutoff), 20), 20000)
	in.src.Filter.Res = min(max(o.Filter.Res+k.Res, 0), 0.98)
	in.src.Filter.Env = o.Filter.Env + k.Env
	in.src.Amp.Attack = o.Amp.Attack * math.Exp2(k.Attack)
	in.src.Amp.Decay = o.Amp.Decay * math.Exp2(k.Decay)
	in.src.Amp.Sustain = min(max(o.Amp.Sustain+k.Sustain, 0), 1)
	in.src.Amp.Release = o.Amp.Release * math.Exp2(k.Release)
	in.src.Drive = min(max(o.Drive+k.Drive, 0), 2)
	in.src.Noise = min(max(o.Noise+k.Noise, 0), 1)
	lc := in.p.live
	lc.tune, lc.width, lc.fm, lc.pan = float32(k.Tune), float32(k.Width), float32(k.FM), float32(k.Pan)
	lc.lfoRate, lc.lfoDepth = float32(math.Exp2(k.LFORate)), float32(max(1+k.LFODepth, 0))
	lc.vowel = 0
	if _, ok := formants[k.Vowel]; ok {
		lc.vowel = k.Vowel
	}
	lc.mod, lc.press = float32(min(max(k.Mod, 0), 1)), float32(min(max(k.Pressure, 0), 1))
	in.level = float32(math.Pow(10, k.Gain/20))
	if in.vs != nil {
		for _, v := range in.vs.vs {
			if v.on {
				v.amp.set(in.src.Amp)
			}
		}
	}
}

// Render fills l and r, as long as each other, with the instrument's
// sound.
func (in *Instrument) Render(l, r []float32) { in.RenderParts(l, r, nil) }

// Held returns how many notes the instrument holds: struck and not let
// go, or let go while the pedal holds them.
func (in *Instrument) Held() int { return in.n }

// Sounding reports whether a note still sounds.
func (in *Instrument) Sounding() bool {
	if in.vs != nil {
		for _, v := range in.vs.vs {
			if v.on {
				return true
			}
		}
	}
	if in.hs != nil {
		for i := range in.hs.hs {
			if in.hs.hs[i].on {
				return true
			}
		}
	}
	if in.sf != nil {
		for i := range in.sf.vs {
			if in.sf.vs[i].on {
				return true
			}
		}
	}
	return false
}

// Tail returns how long, in seconds, the instrument rings once its
// notes are let go: its envelope's release, as the knobs stretch it, or
// a drums patch's longest drum.
// It counts the patch as it stands now, with the knobs as last set: a
// note started before a knob changed may ring longer.
func (in *Instrument) Tail() float64 {
	if in.p.kind == kindFont {
		// A bank's release is its regions' own, a second or two at most
		// for most; a cymbal or a held piano note rings longer.
		tail, drums := 1.0, 0.0
		if in.p.fontKit != nil {
			for _, d := range in.p.fontKit {
				if e := d.plays(); e != nil {
					drums = max(drums, drumTail*max(e.Decay, 1))
				} else if d != nil {
					tail = max(tail, d.ringTime()/fontTail)
				}
			}
		}
		return max(fontTail*tail*math.Exp2(in.k.Release), drums)
	}
	if in.p.kind != kindDrums {
		return in.src.Amp.Release
	}
	tail := 0.0
	for _, d := range in.p.kit {
		if d.kind == recorded {
			tail = max(tail, d.ringTime())
			continue
		}
		tail = max(tail, drumTail*max(d.Decay, 1))
	}
	return tail
}

// Pass hands what the player holds to instrument to, as a sound
// changes under the player's hands: each pedal down goes down on to,
// and each note held starts again on to, at its pitch, velocity, bend
// and group, the notes the pedal holds held there by it too. On in,
// every note lets go and rings out through its release. A drums patch
// keeps the notes passed to it without striking them, as a drum struck
// rings out by itself, and passes them on to the sound after it.
func (in *Instrument) Pass(to *Instrument) {
	for i := range in.pedals {
		if pd := &in.pedals[i]; pd.used && pd.down {
			to.pedal(pd.group, 1, pd.live)
		}
	}
	// held runs oldest first, so a note the pedal holds starts before a
	// newer one of its ID, which takes the ID.
	for i := range in.n {
		h := in.held[i]
		if to.p.kind == kindDrums {
			if to.n < maxLive {
				h.v, h.age = nil, 0
				to.held[to.n] = h
				to.n++
			}
			continue
		}
		to.noteOn(h.id, float64(h.n.pitch), float64(h.n.vel), h.group, h.turn, h.n.seed, h.live)
		if h.bend != 0 {
			to.bend(h.id, float64(h.bend), h.live)
		}
		if h.mod != 0 {
			to.mod(h.id, float64(h.mod), h.live)
		}
		if h.press != 0 {
			to.pressure(h.id, float64(h.press), h.live)
		}
		if h.timbre != 0 {
			to.timbre(h.id, float64(h.timbre), h.live)
		}
		if h.sustained {
			to.noteOff(h.id, h.live)
		}
	}
	in.Release()
}

// Release lets go of every note, and lifts every pedal.
func (in *Instrument) Release() {
	for in.n > 0 {
		in.let(in.n - 1)
	}
	in.pedals = [maxPedals]pedal{}
}

// Silence stops every note at once, and lifts every pedal; a patch's
// Vowels start again from the first.
func (in *Instrument) Silence() {
	in.Release()
	in.vowels = [2]int{}
	if in.vs != nil {
		for _, v := range in.vs.vs {
			v.on = false
		}
	}
	if in.hs != nil {
		for i := range in.hs.hs {
			in.hs.hs[i].on = false
		}
	}
	if in.sf != nil {
		in.sf.silence()
	}
}

// ReleasePart lets go of every note of the part live says, and lifts
// that part's pedals, as Release does for both.
func (in *Instrument) ReleasePart(live bool) {
	for i := in.n - 1; i >= 0; i-- {
		if in.held[i].live == live {
			in.let(i)
		}
	}
	for i := range in.pedals {
		if pd := &in.pedals[i]; pd.used && pd.live == live {
			*pd = pedal{}
		}
	}
}

// SilencePart stops every note of the part live says at once, and lifts
// that part's pedals, as Silence does for both: a song that jumps stops
// its own notes, and the keys held play on.
func (in *Instrument) SilencePart(live bool) {
	in.ReleasePart(live)
	in.vowels[partOf(live)] = 0
	if in.vs != nil {
		for _, v := range in.vs.vs {
			if v.live == live {
				v.on = false
			}
		}
	}
	if in.hs != nil {
		for i := range in.hs.hs {
			if in.hs.hs[i].live == live {
				in.hs.hs[i].on = false
			}
		}
	}
	if in.sf != nil {
		for i := range in.sf.vs {
			if in.sf.vs[i].livePart == live {
				in.sf.vs[i].on = false
			}
		}
	}
}

// LiveSounding reports whether a note of the live part is still held,
// or still sounds: a key held whose voice a song's note took counts, as
// it plays again where the patch changes.
func (in *Instrument) LiveSounding() bool {
	for i := range in.n {
		if in.held[i].live {
			return true
		}
	}
	if in.vs != nil {
		for _, v := range in.vs.vs {
			if v.on && v.live {
				return true
			}
		}
	}
	if in.hs != nil {
		for i := range in.hs.hs {
			if h := &in.hs.hs[i]; h.on && h.live {
				return true
			}
		}
	}
	if in.sf != nil {
		for i := range in.sf.vs {
			if v := &in.sf.vs[i]; v.on && v.livePart {
				return true
			}
		}
	}
	return false
}

// fontTail is how long, in seconds, a SoundFont patch is taken to ring
// once let go, and drumTail how long the engine's longest drum, a crash,
// rings at its own Decay.
const (
	fontTail = 3
	drumTail = 6.6
)

// Retune plays next's patch in place of its own, the notes sounding as
// well as those to come, where the two patches are alike in shape, as a
// patch edited is to itself before: of one kind, other than drums, with
// as many voices, the same waves and as many copies of each, the same
// filter, as many LFOs, and the same vowel bank. The notes sounding
// play on, through their envelopes, at the knobs as last set. It reports
// whether it did; where it did not, the caller hands the notes on with
// Pass. It allocates nothing, so it runs on the audio thread, and next
// is used up: play it no more.
func (in *Instrument) Retune(next *Instrument) bool {
	if !in.p.sameShape(next.p) {
		return false
	}
	live := in.p.live
	live.modR, live.pressR, live.timbR = next.p.live.modR, next.p.live.pressR, next.p.live.timbR
	in.orig, in.src = next.orig, next.src
	*in.p = *next.p
	in.p.src, in.p.live = &in.src, live
	if in.hs == nil {
		in.hs = next.hs
	}
	in.SetKnobs(in.k)
	if in.vs != nil {
		for _, v := range in.vs.vs {
			if v.on {
				v.fenv.set(in.src.FilterEnv)
			}
		}
	}
	return true
}

// sameShape reports whether p and q are alike enough in shape for a
// voice playing one to play on with the other, as Retune says.
func (p *patch) sameShape(q *patch) bool {
	if p.kind == kindFont && (p.font != q.font || p.src.Bank != q.src.Bank || p.src.Program != q.src.Program) {
		return false
	}
	if p.kind != q.kind || p.kind == kindDrums || p.poly != q.poly || len(p.osc) != len(q.osc) ||
		p.filter != q.filter || len(p.lfo) != len(q.lfo) || p.vocoder != q.vocoder || p.singer != q.singer {
		return false
	}
	for i := range p.osc {
		a, b := &p.osc[i], &q.osc[i]
		if a.wave != b.wave || a.unison != b.unison || a.Sync != b.Sync || a.Ring != b.Ring {
			return false
		}
	}
	return true
}

// Vowel returns the vowel note id sings, as a, or 0 where it sings
// none or is not held.
func (in *Instrument) Vowel(id int32) byte {
	if h := in.control(id, false); h != nil {
		return h.n.vowel
	}
	return 0
}
