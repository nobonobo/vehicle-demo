package car

import (
	"math"
	"math/rand"

	"github.com/mokiat/lacking/core/audio"
)

// slipSoundSampleRate is the sample rate the slip noise loop is
// synthesized at.
const slipSoundSampleRate = 44100

// SlipSound is the car's procedural tire slip sound: a short
// synthesized loop of a wobbling squeal tone over filtered
// noise, with a gated scratch layer for grit, played on loop
// through the audio API. The view feeds it the car's slip level
// (see CarSystem.SlipSoundLevel) once per frame: the gain
// follows the level, and the low-pass cutoff and the playback
// rate open up with it, so a gentle scrub stays low and quiet
// while a full slide squeals high. No recorded samples.
//
// All methods must be called from the thread the audio API is
// bound to (the UI / main thread), like the rest of the audio
// API.
type SlipSound struct {
	bus      audio.Bus
	media    audio.Media
	playback audio.Playback

	volume  float64
	enabled bool

	playing bool
	paused  bool
	gain    float64
	rate    float64
}

// NewSlipSound synthesizes the loop and prepares the playback
// (not yet started) on a bus of its own. Call Start to begin.
func NewSlipSound(api audio.API, params SoundParams) *SlipSound {
	frames := synthesizeSlipLoop(slipSoundSampleRate)
	bus := api.CreateBus(audio.BusSettings{})
	media := api.CreateMedia(audio.MediaData{
		Frames:     frames,
		SampleRate: slipSoundSampleRate,
	})
	playback := api.CreatePlayback(bus, media, audio.PlaybackSettings{
		UseLowPassFilter: true,
	})
	playback.SetLooping(true)
	return &SlipSound{
		bus:      bus,
		media:    media,
		playback: playback,
		volume:   params.SlipVolume,
		enabled:  params.SlipEnabled,
		rate:     1,
	}
}

// Enabled reports whether the sound is switched on in the
// params.
func (s *SlipSound) Enabled() bool {
	return s.enabled
}

// ApplyParams applies new sound params live: the volume takes
// effect on the next Update, and disabling stops the playback
// (enabling does not start it; the caller starts it when the
// play view is active).
func (s *SlipSound) ApplyParams(params SoundParams) {
	s.volume = params.SlipVolume
	s.enabled = params.SlipEnabled
	if !s.enabled {
		s.Stop()
	}
}

// Start begins the loop from the beginning. It is a no-op when
// the sound is disabled or already playing.
func (s *SlipSound) Start() {
	if !s.enabled || s.playing {
		return
	}
	s.rate = 1
	s.gain = 0
	s.playback.SetPlaybackRate(1)
	s.playback.SetGain(0)
	s.playback.Start(0)
	s.playing = true
	s.paused = false
}

// Stop halts the loop.
func (s *SlipSound) Stop() {
	if !s.playing {
		return
	}
	s.playback.Stop()
	s.playing = false
	s.paused = false
}

// Pause temporarily halts the loop (the escape menu), keeping
// the position. Resume continues it.
func (s *SlipSound) Pause() {
	if !s.playing || s.paused {
		return
	}
	s.playback.Pause()
	s.paused = true
}

// Resume continues a paused loop.
func (s *SlipSound) Resume() {
	if !s.playing || !s.paused {
		return
	}
	s.playback.Resume()
	s.paused = false
}

// Update advances the sound by one step: the gain follows the
// slip level, the playback rate rises slightly with it, and the
// low-pass cutoff opens up with it. Gain and rate are smoothed
// so the fixed-step input changes do not zipper. It is a no-op
// unless the loop is playing and unpaused.
func (s *SlipSound) Update(elapsedSeconds, level float64) {
	if !s.playing || s.paused {
		return
	}
	level = math.Min(math.Max(level, 0), 1)
	targetGain := s.volume * level
	targetRate := 0.9 + 0.5*level

	gainAlpha := 1 - math.Exp(-elapsedSeconds/0.03)
	rateAlpha := 1 - math.Exp(-elapsedSeconds/0.08)
	s.gain += (targetGain - s.gain) * gainAlpha
	s.rate += (targetRate - s.rate) * rateAlpha

	s.playback.SetPlaybackRate(float32(s.rate))
	s.playback.SetGain(float32(s.gain))
	if filter := s.playback.LowPassFilter(); filter != nil {
		filter.SetFrequency(float32(700 + 3300*level))
	}
}

// Release frees the playback, the media and the bus.
func (s *SlipSound) Release() {
	s.Stop()
	s.playback.Release()
	s.media.Release()
	s.bus.Release()
}

// synthesizeSlipLoop renders one second of slip sound at the
// given sample rate. The squeal is a tone stack — a fundamental
// with a slightly detuned partner (their beating is the wobble)
// and a second harmonic, under a slow amplitude wobble — over a
// bed of low-passed noise. The grit is a scratch layer: the
// difference between a rougher and a smoother low-pass of the
// same noise (a band of coarse texture), chopped by two slow
// gates so it judders instead of hissing. The noise comes from
// a fixed-seed generator, so the loop is the same on every run.
// Every tone and gate runs an integer number of cycles per
// loop, so they tile exactly; the low-passes settle into their
// periodic steady state (see lowPassedSlipNoise), so the noise
// layers tile too. Normalized by RMS, capping the peak, like
// the engine loop.
func synthesizeSlipLoop(sampleRate int) []audio.Frame {
	count := sampleRate // one second
	rng := rand.New(rand.NewSource(20261128))

	white := make([]float64, count)
	for i := range white {
		white[i] = rng.Float64()*2 - 1
	}
	bed := lowPassedSlipNoise(white, 0.18)
	rough := lowPassedSlipNoise(white, 0.45)

	samples := make([]float64, count)
	for i := range samples {
		t := float64(i) / float64(sampleRate)
		wobble := 0.75 + 0.25*math.Sin(2*math.Pi*11*t)
		tone := math.Sin(2*math.Pi*1100*t) +
			0.6*math.Sin(2*math.Pi*1108*t) +
			0.35*math.Sin(2*math.Pi*2200*t)
		gate := (0.55 + 0.45*math.Sin(2*math.Pi*41*t)) *
			(0.7 + 0.3*math.Sin(2*math.Pi*27*t))
		scratch := (rough[i] - bed[i]) * gate
		samples[i] = 0.30*bed[i] + 0.55*wobble*tone/1.95 + 0.6*scratch
	}

	sum := 0.0
	peak := 0.0
	for _, v := range samples {
		sum += v * v
		if math.Abs(v) > peak {
			peak = math.Abs(v)
		}
	}
	scale := 1.0
	if rms := math.Sqrt(sum / float64(count)); rms > 0 {
		scale = 0.35 / rms
	}
	if peak*scale > 0.95 {
		scale = 0.95 / peak
	}
	frames := make([]audio.Frame, count)
	for i, v := range samples {
		frames[i] = audio.Frame{Left: float32(v * scale), Right: float32(v * scale)}
	}
	return frames
}

// lowPassedSlipNoise returns a copy of the given noise run
// through a one-pole low-pass with the given per-sample pole.
// The filter runs over the buffer twice, starting the second
// pass with the state the first pass ended in, which settles it
// into its periodic steady state: the result tiles exactly, so
// layers built from it (the bed, and the scratch as a difference
// of two such layers) wrap without a click.
func lowPassedSlipNoise(samples []float64, pole float64) []float64 {
	out := make([]float64, len(samples))
	copy(out, samples)
	state := 0.0
	for pass := 0; pass < 2; pass++ {
		for i := range out {
			state += pole * (out[i] - state)
			out[i] = state
		}
	}
	return out
}
