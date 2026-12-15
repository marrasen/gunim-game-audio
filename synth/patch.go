package synth

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/marrasen/gunim-game-audio/soundfont"
)

// A Patch is an instrument: how a note sounds.
//
// A synth patch is subtractive, as an analogue synth: its oscillators,
// layered, run through a filter, shaped by an envelope, and moved by
// LFOs. A pluck patch plucks a string, as Karplus and Strong did, and
// then runs through the same filter. A drums patch is a kit of drums,
// each made in code, played by name.
type Patch struct {
	// Kind is synth, the default, pluck or drums.
	Kind string
	// Osc are the oscillators, layered.
	Osc []Osc
	// Noise is how much white noise joins them.
	Noise float64
	// Filter shapes the oscillators' sound.
	Filter Filter
	// Amp shapes the note's level, and FilterEnv its filter, by
	// Filter.Env octaves at its peak.
	Amp, FilterEnv Env
	LFO            []LFO
	// Poly is how many notes play at once; 1 plays one at a time,
	// gliding from note to note over Glide seconds.
	Poly  int
	Glide float64
	// Slide glides only into a note that starts while the one before is
	// still held, as a TB-303 slides between tied notes; a note after a
	// rest jumps to its pitch. A track's legato over 1 ties its notes.
	Slide bool `json:",omitempty"`
	// Accent is how many octaves an accented note opens the filter by,
	// as a TB-303's accent sweeps it: a note of velocity 1 is accented,
	// its filter envelope falling in 0.2 s, and accents close together
	// stack, each opening it further, as the 303's capacitor charges
	// before it has drained. Give the notes not accented a velocity
	// under 1.
	Accent float64 `json:",omitempty"`
	// Drive saturates the oscillators before the filter, from 0.
	Drive float64
	// Drift detunes each note by up to that many cents, at random, as
	// an analogue synth's oscillators drift: a chord's notes beat
	// against each other, and no two notes are quite alike.
	Drift float64
	// Vowel makes the patch sing a vowel, a, e, i, o or u, as a voice
	// does; a track's vowel parameter changes it note by note.
	Vowel string
	// Vowels are vowels an [Instrument] sings in turn, a note each,
	// written apart by spaces, as "a i o u e": the way a song's track
	// changes its vowel note by note, for a sound played live. A song's
	// track sings its own vowel parameter, and leaves Vowels be.
	Vowels string `json:",omitempty"`
	// Vocoder sings the vowel through a vocoder's ten bands, as a
	// Roland VP-330's, in place of a voice's three resonances: the
	// robot's voice of electronic pop, which a track's vowels make speak.
	Vocoder bool `json:",omitempty"`
	// Singer sings the vowel as a voice of its type does, through the
	// five formants of a bass, baritone, tenor, alto or soprano, in
	// place of three; with a glottal oscillator, a voice sings.
	Singer string `json:",omitempty"`
	// Pluck is how a pluck patch's string sounds.
	Pluck Pluck
	// Arpeggio plays a chord as one voice, its notes in turn, fast, as a
	// Commodore 64's tunes do.
	Arpeggio *Arpeggio
	// Chip steps the level as a console does, and Bend slides each note
	// in from off its pitch.
	Chip *Chip
	Bend *Bend
	// Kit is a drums patch's drums, by the names a pattern plays them
	// by. A name the kit leaves out is a drum of the same name, as bd,
	// sn, cp, hh, oh, rim, lt, mt, ht, cr, rd, sh, snap, tim, boom,
	// riser, down, the syn-toms syn1 to syn3, cb, a cowbell, bd9, a
	// TR-909's kick, mtl, a metal hit, or tamb, a tambourine; see Drum.
	//
	// A SoundFont bank's kit plays the bank's recorded drums, and Kit
	// changes them, each by its note, as "38": its Tune, its Decay, its
	// Tone, here from -1, darker, to 1, its Gain, Pan and Click. An entry
	// with a Type plays the engine's drum of it in place of the bank's.
	Kit map[string]Drum
	// Gain is the patch's level, 1 by default.
	Gain float64
	// SoundFont plays the patch on the SoundFont bank a program
	// registered by this name with RegisterSoundFont: its Program of
	// Bank, sampled. Where no bank of the name is registered, as in a
	// game that ships none, the patch plays as its other fields say, or,
	// with none, as General MIDI's Program does on the engine's own
	// instruments, or its kit for a kit, so a song sounds without the
	// bank, only less real.
	SoundFont     string `json:",omitempty"`
	Bank, Program int    `json:",omitempty"`
	// FontKit says the bank's program is a drum kit, a drum to a key,
	// though not in DrumBank, as a bank of one kit keeps it in bank 0.
	FontKit bool `json:",omitempty"`
	// Mod and Pressure are how an [Instrument]'s notes answer the mod
	// wheel and the key's pressure. Nil answers as [Patch.Responses]
	// says a patch of its kind does.
	Mod, Pressure *Response `json:",omitempty"`
	// Timbre is how an [Instrument]'s notes answer their timbre, MPE's CC74. Nil answers as
	// [Patch.TimbreResponse] says.
	Timbre *Response `json:",omitempty"`
}

// Response is how a patch answers a controller a player moves as a note
// sounds, the mod wheel or the key's pressure, with the controller at
// its top: half as far at half way.
type Response struct {
	// Vibrato swings the pitch by up to that many semitones either way,
	// five and a half times a second.
	Vibrato float64
	// Bright opens the filter by that many octaves, and turns an fm
	// wave's index up by as many, brightening the sound.
	Bright float64
	// Level turns the note up by that many decibels, or down below 0.
	Level float64
	// Vowel moves the vowel sung along a, e, i, o and u by that many,
	// for a patch that sings one.
	Vowel float64
}

// Responses returns how the patch answers the mod wheel and the key's
// pressure: its own Mod and Pressure where set, or else as a patch of
// its kind does. The mod wheel brings in a vibrato. Pressure opens the
// filter, or turns up an fm wave's index, and turns the note up; a patch
// that sings opens its vowel a step too. A drum kit answers neither.
func (p *Patch) Responses() (mod, pressure Response) {
	if p.Kind == "drums" {
		return Response{}, Response{}
	}
	mod = Response{Vibrato: 0.4}
	pressure = Response{Level: 3}
	if p.brightens() {
		pressure.Bright = 1.5
	} else {
		pressure.Level = 5
	}
	if p.Vowel != "" || p.Vowels != "" {
		pressure.Vowel = 1
	}
	if p.Mod != nil {
		mod = *p.Mod
	}
	if p.Pressure != nil {
		pressure = *p.Pressure
	}
	return mod, pressure
}

// TimbreResponse returns how the patch answers a note's timbre: its own Timbre where set, or else by opening the
// filter, or turning up an fm wave's index, by 2 octaves, and moving a sung vowel a step. A patch with neither,
// and a drum kit, answers nothing. A timbre of 0 leaves the sound as the patch has it.
func (p *Patch) TimbreResponse() Response {
	if p.Timbre != nil {
		return *p.Timbre
	}
	var r Response
	if p.Kind == "drums" {
		return r
	}
	if p.brightens() {
		r.Bright = 2
	}
	if p.Vowel != "" || p.Vowels != "" {
		r.Vowel = 1
	}
	return r
}

// brightens says the patch has a filter or an fm wave that the controllers can open.
func (p *Patch) brightens() bool {
	switch p.Filter.Type {
	case "lp", "lp24", "sidlp", "bp", "sidbp":
		return true
	}
	for _, o := range p.Osc {
		if o.Wave == "fm" {
			return true
		}
	}
	return false
}

// Osc is one of a synth patch's oscillators.
type Osc struct {
	// Wave is saw, square, pulse, tri, sine, or fm, a sine whose phase
	// another sine moves, as a bell or an electric piano. A Commodore
	// 64's SID chip gives noise, pitched by the note as its noise is, and
	// the waves it makes of two at once, sawtri, pulsetri and pulsesaw,
	// thin and buzzing; and glottal, a voice's buzz, the air through
	// its vocal folds, to sing through a Singer's formants.
	Wave string
	// The Nintendo chips give nespulse, a pulse snapped to the widths of
	// 12.5, 25, 50 and 75% they have; nestri, the NES's stepped triangle;
	// nesnoise and nesmetal, the NES's noise in its long mode and its
	// short, metallic one; and gbwave, the Game Boy's wave channel,
	// playing Table.
	//
	// Table is a gbwave's wave: 32 steps of 0 to 15, GBWave where empty.
	Table []int
	// Sync restarts it each time the oscillator before it starts a
	// cycle, and Ring turns it over each half cycle of that one, as the
	// SID's hard sync and ring modulation do.
	Sync, Ring bool
	// Octave and Semi move it from the note, and Detune by cents.
	Octave int
	Semi   float64
	Detune float64
	// Level is how loud it is in the layer, 1 by default.
	Level float64
	// Unison is how many copies of it play, each Spread cents apart,
	// spread between the speakers, as a supersaw: 7 copies 30 cents
	// apart sound huge.
	Unison int
	Spread float64
	// Width is a pulse's width, from 0 to 1; 0.5 is a square.
	Width float64
	// Ratio is an fm wave's modulator's frequency, a multiple of the
	// note's, and Index how far it moves the phase, falling to
	// Index*Sustain over Decay seconds.
	Ratio, Index, Decay, Sustain float64
}

// Arpeggio is a patch's fast arpeggio, as a Commodore 64 plays a chord
// on one voice.
type Arpeggio struct {
	// Steps are the semitones above the note it steps through, as 0 4 7.
	Steps []int
	// Chord plays a track's chords, ch, so, their notes for steps.
	Chord bool
	// Hz is how many steps a second, 50 by default, a PAL machine's
	// frames.
	Hz float64
}

// Filter is a synth patch's filter.
type Filter struct {
	// Type is lp, a lowpass of 12 dB an octave; lp24, of 24; hp; bp; or
	// none. sidlp, sidbp, sidhp and sidnotch are the SID chip's filter,
	// of 12 dB an octave, its resonance rough and its sound driven, as
	// the 6581's is.
	Type string
	// Cutoff is where it cuts, in hertz, and Res its resonance, from 0
	// to 1.
	Cutoff, Res float64
	// Env is how many octaves the filter envelope opens it by, and Key
	// how far it follows the note, from 0 to 1, and Vel how many octaves
	// a note's velocity opens it by.
	Env, Key, Vel float64
}

// Pluck is how a pluck patch's string sounds.
type Pluck struct {
	// Decay is how long the string rings, in seconds, and Bright how
	// bright its pluck is, from 0 to 1.
	Decay, Bright float64
	// Body is how much the string sounds through a body, as a violin's
	// or a guitar's, from 0 to 1.
	Body float64
}

// Drum is a drum of a kit.
type Drum struct {
	// Type is what it is: kick, snare, clap, hat, ohat, rim, tom,
	// crash, ride, shaker, snap, timpani, boom, riser or down; syntom, an
	// electronic tom as a Simmons drum's, its pitch diving; cowbell, a
	// TR-808's; kick909, a TR-909's kick, its pitch falling fast from
	// high with a click; metal, a struck piece of metal, its partials
	// clanging; tambourine, its jingles clashing; mkick, mtom or msnare,
	// a kick, a tom or a snare modelled as a struck drum head; mhat,
	// mohat, mcrash or mride, a hat or a cymbal modelled as struck metal;
	// a drum machine's, modelled on its circuits: the TR-808's tr808kick,
	// tr808snare, tr808tom, tr808conga, tr808rim, tr808clap, tr808clave,
	// tr808maracas, tr808cowbell, tr808hat, tr808ohat or tr808cymbal, the
	// TR-909's tr909kick, tr909snare, tr909tom, tr909rim, tr909clap,
	// tr909hat, tr909ohat, tr909crash or tr909ride, or the Simmons
	// SDS-V's sdskick, sdssnare or sdstom; or the SID's, built a frame at a time as a Commodore 64's drums are:
	// sidkick, sidsnare, sidclap, sidhat, sidohat, sidtom or sidzap; or
	// the NES's and Game Boy's, at 60 frames a second: neskick, nessnare,
	// neshat, nesohat, nestom or nesmetal. A drum named for its type needs
	// no Type.
	Type string
	// Tune moves its pitch in semitones, Decay stretches how long it
	// rings, 1 by default, and Tone brightens it, from 0 to 1.
	Tune, Decay, Tone float64
	// Gain is its level, 1 by default, and Pan its place between the
	// speakers.
	Gain, Pan float64
	// Strike is where a modelled drum is struck, from its centre, 0, to
	// its edge, 1, and Bend how far a hard hit raises its pitch; 0 takes
	// the drum's own for either.
	Strike float64 `json:",omitempty"`
	Bend   float64 `json:",omitempty"`
	// The deep settings. Each is 0 for the drum's own sound, so a kit
	// that leaves them sounds as it always has; [DrumShape] says which a
	// drum reads.
	//
	// Sweep moves how far its pitch dives as it is struck, in octaves,
	// from -2 to 2, added to the drum's own dive; SweepTime stretches how
	// long the dive takes, from 0.25 to 4, 1 for its own.
	Sweep     float64 `json:",omitempty"`
	SweepTime float64 `json:",omitempty"`
	// Click turns the strike's click down, to none at -1, or up, to four
	// times at 1; a drum that has no click of its own gains one as Click
	// rises past 0.
	Click float64 `json:",omitempty"`
	// Noise leans its sound towards its noise, up to 1, or towards its
	// body, down to -1: the noise four times as loud at 1 and the body
	// half, and the other way at -1.
	Noise float64 `json:",omitempty"`
	// Spread moves a metal drum's partials apart, up to 1, or together,
	// down to -1, round the middle of them: at 1 each stands twice as far
	// from the middle in pitch, at -1 half as far.
	Spread float64 `json:",omitempty"`
	// Filter and Drive are the drum's own filter and distortion, whatever
	// the drum. Filter closes from the top as it falls from 0 to -1, so
	// only the lows are left, and from the bottom as it rises to 1, so
	// only the highs are. Drive runs from 0, for none, to 1.
	Filter float64 `json:",omitempty"`
	Drive  float64 `json:",omitempty"`
	// Velocity is how much softer a soft hit plays: 0 as the drum has it,
	// -1 plays every hit as the hardest, and 1 makes a soft hit twice as
	// many decibels softer.
	Velocity float64 `json:",omitempty"`
	// From is a recording from elsewhere that plays the drum, in any kit,
	// where Type is "".
	From DrumSource `json:",omitzero"`
	// Key is the note a SoundFont kit plays it on, where its patch names
	// a bank: 0 takes General MIDI's for its name, as 36 for bd, or, for
	// a drum named by a number, as GMKit's are, that note.
	Key int
}

// drumNames are the drums a kit has by name.
var drumNames = map[string]string{
	"bd": "kick", "kick": "kick",
	"sn": "snare", "snare": "snare",
	"cp": "clap", "clap": "clap",
	"hh": "hat", "hat": "hat",
	"oh": "ohat", "ohat": "ohat",
	"rim": "rim",
	"lt":  "tom", "mt": "tom", "ht": "tom", "tom": "tom",
	"cr": "crash", "crash": "crash",
	"rd": "ride", "ride": "ride",
	"sh": "shaker", "shaker": "shaker",
	"snap": "snap",
	"tim":  "timpani", "timpani": "timpani",
	"boom":  "boom",
	"riser": "riser",
	"down":  "down",
	"sbd":   "sidkick", "ssn": "sidsnare", "scp": "sidclap", "shh": "sidhat", "soh": "sidohat",
	"stom": "sidtom", "szap": "sidzap",
	"nbd": "neskick", "nsn": "nessnare", "nhh": "neshat", "noh": "nesohat", "ntom": "nestom", "nclk": "nesmetal",
	"ncp":  "nesclap",
	"syn1": "syntom", "syn2": "syntom", "syn3": "syntom", "syntom": "syntom",
	"cb": "cowbell", "cowbell": "cowbell",
	"bd9": "kick909", "kick909": "kick909",
	"mtl": "metal", "metal": "metal",
	"tamb": "tambourine", "tambourine": "tambourine",
	"mbd": "mkick", "mkick": "mkick",
	"mlt": "mtom", "mmt": "mtom", "mht": "mtom", "mtom": "mtom",
	"msn": "msnare", "msnare": "msnare",
	"mhh": "mhat", "mhat": "mhat", "moh": "mohat", "mohat": "mohat",
	"mcr": "mcrash", "mcrash": "mcrash", "mrd": "mride", "mride": "mride",
	"tr8bd": "tr808kick", "tr8sn": "tr808snare", "tr8lt": "tr808tom", "tr8mt": "tr808tom", "tr8ht": "tr808tom",
	"tr8lc": "tr808conga", "tr8mc": "tr808conga", "tr8hc": "tr808conga", "tr8rs": "tr808rim", "tr8cp": "tr808clap",
	"tr8cl": "tr808clave", "tr8ma": "tr808maracas", "tr8cb": "tr808cowbell", "tr8hh": "tr808hat", "tr8oh": "tr808ohat",
	"tr8cy": "tr808cymbal",
	"tr9bd": "tr909kick", "tr9sn": "tr909snare", "tr9lt": "tr909tom", "tr9mt": "tr909tom", "tr9ht": "tr909tom",
	"tr9rs": "tr909rim", "tr9cp": "tr909clap", "tr9hh": "tr909hat", "tr9oh": "tr909ohat", "tr9cr": "tr909crash",
	"tr9rd": "tr909ride",
	"sdsbd": "sdskick", "sdssn": "sdssnare", "sdslt": "sdstom", "sdsmt": "sdstom", "sdsht": "sdstom",
}

// tomTune tunes the low and high toms either side of the middle one,
// and the syn-toms, syn1 the highest, as a kit numbers its toms.
var tomTune = map[string]float64{"lt": -5, "ht": 5, "syn1": 5, "syn3": -5, "mlt": -5, "mht": 5,
	"tr8lt": -6, "tr8ht": 5, "tr8lc": -7, "tr8hc": 7, "tr9lt": -5, "tr9ht": 5, "sdslt": -5, "sdsht": 5}

// The types of drum.
const (
	drKick = iota
	drSnare
	drClap
	drHat
	drOHat
	drRim
	drTom
	drCrash
	drRide
	drShaker
	drSnap
	drTimpani
	drBoom
	drRiser
	drDown
	drSIDKick
	drSIDSnare
	drSIDClap
	drSIDHat
	drSIDOHat
	drSIDTom
	drSIDZap
	drNESKick
	drNESSnare
	drNESHat
	drNESOHat
	drNESTom
	drNESMetal
	drNESClap
	drSynTom
	drCowbell
	drKick909
	drMetal
	drTambourine
	drModalKick
	drModalTom
	drModalSnare
	drModalHat
	drModalOHat
	drModalCrash
	drModalRide
	drTR808Kick
	drTR808Snare
	drTR808Tom
	drTR808Conga
	drTR808Rim
	drTR808Clap
	drTR808Clave
	drTR808Maracas
	drTR808Cowbell
	drTR808Hat
	drTR808OHat
	drTR808Cymbal
	drTR909Kick
	drTR909Snare
	drTR909Tom
	drTR909Rim
	drTR909Clap
	drTR909Hat
	drTR909OHat
	drTR909Crash
	drTR909Ride
	drSDSKick
	drSDSSnare
	drSDSTom
)

var drumTypes = map[string]int{
	"kick": drKick, "snare": drSnare, "clap": drClap, "hat": drHat, "ohat": drOHat, "rim": drRim,
	"tom": drTom, "crash": drCrash, "ride": drRide, "shaker": drShaker, "snap": drSnap,
	"timpani": drTimpani, "boom": drBoom, "riser": drRiser, "down": drDown,
	"sidkick": drSIDKick, "sidsnare": drSIDSnare, "sidclap": drSIDClap, "sidhat": drSIDHat, "sidohat": drSIDOHat,
	"sidtom": drSIDTom, "sidzap": drSIDZap,
	"neskick": drNESKick, "nessnare": drNESSnare, "neshat": drNESHat, "nesohat": drNESOHat, "nestom": drNESTom, "nesmetal": drNESMetal,
	"nesclap": drNESClap,
	"syntom":  drSynTom, "cowbell": drCowbell, "kick909": drKick909, "metal": drMetal, "tambourine": drTambourine,
	"mkick": drModalKick, "mtom": drModalTom, "msnare": drModalSnare, "mhat": drModalHat, "mohat": drModalOHat,
	"mcrash": drModalCrash, "mride": drModalRide,
	"tr808kick": drTR808Kick, "tr808snare": drTR808Snare, "tr808tom": drTR808Tom, "tr808conga": drTR808Conga,
	"tr808rim": drTR808Rim, "tr808clap": drTR808Clap, "tr808clave": drTR808Clave, "tr808maracas": drTR808Maracas,
	"tr808cowbell": drTR808Cowbell, "tr808hat": drTR808Hat, "tr808ohat": drTR808OHat, "tr808cymbal": drTR808Cymbal,
	"tr909kick": drTR909Kick, "tr909snare": drTR909Snare, "tr909tom": drTR909Tom, "tr909rim": drTR909Rim,
	"tr909clap": drTR909Clap, "tr909hat": drTR909Hat, "tr909ohat": drTR909OHat, "tr909crash": drTR909Crash,
	"tr909ride": drTR909Ride, "sdskick": drSDSKick, "sdssnare": drSDSSnare, "sdstom": drSDSTom,
}

// The waves of an oscillator.
const (
	oscSaw = iota
	oscSquare
	oscTri
	oscSine
	oscFM
	oscNoise
	oscSawTri
	oscPulseTri
	oscPulseSaw
	oscTable
	oscNESNoise
)

// The types of filter.
const (
	filterNone = iota
	filterLP
	filterLP24
	filterHP
	filterBP
	filterSIDLP
	filterSIDBP
	filterSIDHP
	filterSIDNotch
)

// The kinds of patch.
const (
	kindSynth = iota
	kindPluck
	kindDrums
	kindFont
)

// patch is a Patch made ready to play: its names read into numbers.
type patch struct {
	src *Patch
	// arpHz is how many notes a second an arpeggio steps through, its
	// steps the semitones it steps through, and arpChord says it plays a
	// track's chords so.
	arpHz    float64
	arpSteps []float32
	arpChord bool
	// chipFrame is how many samples a chip patch's frame lasts, and
	// chipLevels how many steps its level has.
	chipFrame  int64
	chipLevels int
	kind       int
	osc        []osc
	filter     int
	lfo        []lfo
	vowel      byte
	// vowels are the vowels an Instrument's notes sing in turn.
	vowels  []byte
	vocoder bool
	singer  string
	poly    int
	kit     map[string]drum
	gain    float32
	// font is the bank a SoundFont patch plays, and fontKit the drums a
	// bank's kit changes, by note; nil where it changes none.
	font    *soundfont.Font
	fontKit *[128]*drum
	// live is how an Instrument's knobs and its notes' controllers move
	// the patch as it plays; nil for a song's.
	live *liveCtl
}

type osc struct {
	Osc
	wave  int
	level float32
	// ratio is the oscillator's frequency as a multiple of the note's.
	ratio  float32
	unison int
	// table is a cycle of a combined wave.
	table []float32
	// detunes are each copy's frequency multiple, and gl and gr its
	// gains in the left and right channels, its level and place in them.
	detunes []float32
	gl, gr  []float32
}

type lfo struct {
	LFO
	to, wave int
}

// The targets of an LFO.
const (
	toPitch = iota
	toCutoff
	toAmp
	toWidth
	toPan
)

type drum struct {
	Drum
	// mute silences parts of its sound, for [ShapeOf] to hear each
	// part alone.
	mute partMask
	// name is the drum's name in its kit, as bd.
	name string
	kind int
	gain float32
	// key is the note a bank's kit plays it on, 0 for none; prog, where
	// it is not -1, is instead the bank's program it plays, pitched, as
	// the timpani; and fine the semitones a kit's Tune moves it.
	key, prog int
	fine      float64
	// src is the recording its From names, nil for none.
	src *source
}

// fontKeys are the notes General MIDI's kit plays the drums on, by
// their names.
var fontKeys = map[string]int{
	"bd": 36, "kick": 36, "bd9": 36, "kick909": 36, "sn": 38, "snare": 38, "cp": 39, "clap": 39,
	"hh": 42, "hat": 42, "oh": 46, "ohat": 46, "rim": 37, "lt": 43, "mt": 47, "ht": 50, "tom": 47,
	"cr": 49, "crash": 49, "rd": 51, "ride": 51, "sh": 82, "shaker": 82, "cb": 56, "cowbell": 56,
	"tamb": 54, "tambourine": 54, "mtl": 53, "metal": 53,
	"mbd": 36, "mkick": 36, "mlt": 43, "mmt": 47, "mht": 50, "mtom": 47, "msn": 38, "msnare": 38,
	"mhh": 42, "mhat": 42, "moh": 46, "mohat": 46, "mcr": 49, "mcrash": 49, "mrd": 51, "mride": 51,
	"tr8bd": 36, "tr8sn": 38, "tr8lt": 43, "tr8mt": 47, "tr8ht": 50, "tr8lc": 64, "tr8mc": 63, "tr8hc": 62,
	"tr8rs": 37, "tr8cp": 39, "tr8cl": 75, "tr8ma": 70, "tr8cb": 56, "tr8hh": 42, "tr8oh": 46, "tr8cy": 49,
	"tr9bd": 36, "tr9sn": 38, "tr9lt": 43, "tr9mt": 47, "tr9ht": 50, "tr9rs": 37, "tr9cp": 39, "tr9hh": 42,
	"tr9oh": 46, "tr9cr": 49, "tr9rd": 51, "sdsbd": 36, "sdssn": 38, "sdslt": 43, "sdsmt": 47, "sdsht": 50,
}

// fontProgs are the drums a bank plays on one of its instruments,
// pitched, by their names: the timpani, tuned to the chord.
var fontProgs = map[string]int{"tim": 47, "timpani": 47}

// compile readies p, named name for its errors.
func (p *Patch) compile(name string) (*patch, error) {
	if p.SoundFont != "" && p.Kind == "drums" {
		// A kit: the engine's drums, played on the bank's kit where the
		// bank is registered.
		fb := *p
		fb.SoundFont = ""
		c, err := fb.compile(name)
		if err != nil {
			return nil, err
		}
		c.src = p
		if f := SoundFontNamed(p.SoundFont); f != nil {
			c.font = f
			c.poly = min(max(c.poly, 24), 48)
		}
		return c, nil
	}
	if p.SoundFont != "" {
		if f := SoundFontNamed(p.SoundFont); f != nil {
			c := &patch{src: p, kind: kindFont, font: f, gain: 1, poly: p.Poly}
			if p.Gain != 0 {
				c.gain = float32(p.Gain)
			}
			if c.poly <= 0 {
				c.poly = 16
			}
			c.poly = min(c.poly, 48)
			var err error
			if c.fontKit, err = p.fontKit(name); err != nil {
				return nil, err
			}
			return c, nil
		}
		// No bank: the patch as its other fields say, or General MIDI's.
		fb := *p
		fb.SoundFont = ""
		if fb.Kind == "" && len(fb.Osc) == 0 && fb.Noise == 0 {
			gm := GMPatch(p.Program & 127)
			if p.Bank == DrumBank || p.FontKit {
				// A bank's kit: General MIDI's kit of its program.
				gm = p.standIn()
			}
			if p.Gain != 0 {
				gm.Gain *= p.Gain
			}
			if p.Poly > 0 {
				gm.Poly = p.Poly
			}
			fb = *gm
		}
		return fb.compile(name)
	}
	c := &patch{src: p, gain: 1, poly: p.Poly}
	if p.Gain != 0 {
		c.gain = float32(p.Gain)
	}
	switch p.Kind {
	case "", "synth":
		c.kind = kindSynth
	case "pluck":
		c.kind = kindPluck
	case "drums":
		c.kind = kindDrums
	default:
		return nil, fmt.Errorf("synth: patch %s is of kind %q, not synth, pluck or drums", name, p.Kind)
	}
	if c.poly <= 0 {
		c.poly = 8
		if c.kind == kindDrums {
			c.poly = 16
		}
	}
	c.poly = min(c.poly, 32)
	if len(p.Osc) > maxOsc {
		return nil, fmt.Errorf("synth: patch %s has %d oscillators, and plays %d at most", name, len(p.Osc), maxOsc)
	}
	for i, o := range p.Osc {
		co := osc{Osc: o, level: 1, unison: min(max(o.Unison, 1), maxUnison)}
		if o.Level != 0 {
			co.level = float32(o.Level)
		}
		switch o.Wave {
		case "saw", "":
			co.wave = oscSaw
		case "square", "pulse":
			co.wave = oscSquare
			if co.Width == 0 {
				co.Width = 0.5
			}
		case "tri", "triangle":
			co.wave = oscTri
		case "sine":
			co.wave = oscSine
		case "fm":
			co.wave = oscFM
			if co.Ratio == 0 {
				co.Ratio = 1
			}
		case "noise":
			co.wave = oscNoise
		case "nespulse":
			co.wave = oscSquare
			co.Width = snapDuty(co.Width)
		case "nestri":
			co.wave, co.table = oscTable, stepped(nesTriangle)
		case "gbwave":
			steps := o.Table
			if len(steps) == 0 {
				steps = GBWave
			}
			for _, v := range steps {
				if v < 0 || v > 15 {
					return nil, fmt.Errorf("synth: patch %s, oscillator %d, has a step %d in its table, not 0 to 15", name, i+1, v)
				}
			}
			co.wave, co.table = oscTable, stepped(steps)
		case "glottal":
			co.wave, co.table = oscTable, glottalTable
		case "nesnoise", "nesmetal":
			co.wave = oscNESNoise
		case "sawtri", "pulsetri", "pulsesaw":
			co.wave = map[string]int{"sawtri": oscSawTri, "pulsetri": oscPulseTri, "pulsesaw": oscPulseSaw}[o.Wave]
			if co.Width == 0 {
				co.Width = 0.5
			}
			co.table = combined(co.wave, co.Width)
		default:
			return nil, fmt.Errorf("synth: patch %s, oscillator %d, has wave %q, not saw, pulse, tri, sine, fm, noise, sawtri, pulsetri, pulsesaw, nespulse, nestri, nesnoise, nesmetal gbwave or glottal", name, i+1, o.Wave)
		}
		if (o.Sync || o.Ring) && i == 0 {
			return nil, fmt.Errorf("synth: patch %s syncs or rings its first oscillator, which has none before it", name)
		}
		co.ratio = exp2(float32(float64(o.Octave) + o.Semi/12 + o.Detune/1200))
		for u := range co.unison {
			spread, pan := float32(0), float32(0)
			if co.unison > 1 {
				x := float32(u)/float32(co.unison-1)*2 - 1
				spread = x * float32(o.Spread) / 2
				pan = x
				if u%2 == 1 {
					pan = -x
				}
				pan *= 0.9
			}
			co.detunes = append(co.detunes, exp2(spread/1200))
			l, r := panGains(pan)
			co.gl = append(co.gl, l)
			co.gr = append(co.gr, r)
		}
		co.level /= float32(math.Sqrt(float64(co.unison)))
		for u := range co.gl {
			co.gl[u] *= co.level
			co.gr[u] *= co.level
		}
		c.osc = append(c.osc, co)
	}
	if c.kind == kindSynth && len(c.osc) == 0 && p.Noise == 0 {
		return nil, fmt.Errorf("synth: patch %s has no oscillators and no noise", name)
	}
	switch p.Filter.Type {
	case "", "none":
		c.filter = filterNone
	case "lp":
		c.filter = filterLP
	case "lp24":
		c.filter = filterLP24
	case "hp":
		c.filter = filterHP
	case "bp":
		c.filter = filterBP
	case "sidlp":
		c.filter = filterSIDLP
	case "sidbp":
		c.filter = filterSIDBP
	case "sidhp":
		c.filter = filterSIDHP
	case "sidnotch":
		c.filter = filterSIDNotch
	default:
		return nil, fmt.Errorf("synth: patch %s has filter %q, not lp, lp24, hp, bp, sidlp, sidbp, sidhp, sidnotch or none", name, p.Filter.Type)
	}
	if ch := p.Chip; ch != nil {
		hz := ch.Hz
		if hz <= 0 {
			hz = 60
		}
		c.chipFrame = max(int64(rate/hz), 1)
		c.chipLevels = ch.Levels
		if c.chipLevels <= 0 {
			c.chipLevels = 16
		}
	}
	if a := p.Arpeggio; a != nil {
		c.arpHz = a.Hz
		if c.arpHz <= 0 {
			c.arpHz = 50
		}
		c.arpChord = a.Chord
		for _, s := range a.Steps {
			c.arpSteps = append(c.arpSteps, float32(s))
		}
		if !a.Chord && len(c.arpSteps) == 0 {
			return nil, fmt.Errorf("synth: patch %s arpeggiates neither its chords nor steps", name)
		}
	}
	for _, l := range p.LFO {
		cl := lfo{LFO: l, wave: lfoWave(l.Wave)}
		switch l.To {
		case "pitch":
			cl.to = toPitch
		case "cutoff":
			cl.to = toCutoff
		case "amp":
			cl.to = toAmp
		case "width":
			cl.to = toWidth
		case "pan":
			cl.to = toPan
		default:
			return nil, fmt.Errorf("synth: patch %s has an LFO to %q, not pitch, cutoff, amp, width or pan", name, l.To)
		}
		c.lfo = append(c.lfo, cl)
	}
	if p.Vowel != "" {
		if _, ok := formants[p.Vowel[0]]; !ok {
			return nil, fmt.Errorf("synth: patch %s sings vowel %q, not a, e, i, o or u", name, p.Vowel)
		}
		c.vowel = p.Vowel[0]
	}
	for _, w := range strings.Fields(p.Vowels) {
		if _, ok := formants[w[0]]; !ok || len(w) != 1 {
			return nil, fmt.Errorf("synth: patch %s sings vowels %q, which holds %q, not a, e, i, o or u", name, p.Vowels, w)
		}
		c.vowels = append(c.vowels, w[0])
	}
	c.vocoder = p.Vocoder
	if p.Singer != "" {
		if _, ok := singers[p.Singer]; !ok {
			return nil, fmt.Errorf("synth: patch %s sings as %q, not bass, baritone, tenor, alto or soprano", name, p.Singer)
		}
		c.singer = p.Singer
	}
	if c.kind == kindDrums {
		c.kit = map[string]drum{}
		for n, t := range drumNames {
			c.kit[n] = drum{Drum: Drum{Type: t, Tune: tomTune[n]}, name: n, kind: drumTypes[t], gain: 1}
		}
		for n, d := range c.kit {
			d.key, d.prog = fontKeys[n], -1
			if pr, ok := fontProgs[n]; ok {
				d.key, d.prog = 0, pr
			}
			c.kit[n] = d
		}
		for n, d := range p.Kit {
			if d.Recorded() {
				c.kit[n] = sourced(n, d)
				continue
			}
			t := d.Type
			if t == "" {
				t = drumNames[n]
			}
			k, ok := drumTypes[t]
			if !ok {
				return nil, fmt.Errorf("synth: patch %s has drum %s of type %q, which is none of %s", name, n, t, strings.Join(sortedKeys(drumTypes), ", "))
			}
			if d.Tune == 0 {
				d.Tune = tomTune[n]
			}
			d.Type = t
			cd := drum{Drum: d, name: n, kind: k, gain: 1, key: fontKeys[n], prog: -1, fine: p.Kit[n].Tune}
			if pr, ok := fontProgs[n]; ok {
				cd.key, cd.prog = 0, pr
			}
			if key, err := strconv.Atoi(n); err == nil && key > 0 && key < 128 {
				cd.key = key
			}
			if d.Key > 0 {
				cd.key, cd.prog = min(d.Key, 127), -1
			}
			if d.Gain != 0 {
				cd.gain = float32(d.Gain)
			}
			c.kit[n] = cd
		}
	}
	return c, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortStrings(keys)
	return keys
}

// DrumBank is the bank a SoundFont bank keeps its drum kits in.
const DrumBank = 128

// soundFonts are the banks registered, by name.
var soundFonts sync.Map

// RegisterSoundFont registers bank f by name, for patches that name it
// to play on, as SoundFont says; nil unregisters it. Register a bank
// before the songs that play it are played: a patch finds its bank as
// its song starts.
func RegisterSoundFont(name string, f *soundfont.Font) {
	if f == nil {
		soundFonts.Delete(name)
		return
	}
	soundFonts.Store(name, f)
}

// SoundFontNamed returns the bank registered by name, or nil.
func SoundFontNamed(name string) *soundfont.Font {
	if f, ok := soundFonts.Load(name); ok {
		return f.(*soundfont.Font)
	}
	return nil
}
