package car

import (
	"math"

	"github.com/mokiat/lacking/core/audio"
)

// engineSoundSampleRate is the sample rate the engine loop is
// synthesized at.
const engineSoundSampleRate = 44100

// EngineSound is the car's procedural engine sound: a short
// synthesized loop of one full engine cycle (two revolutions of
// a four-cylinder four-stroke, so four power pulses), played on
// loop through the audio API. The playback rate tracks the
// engine revs, the gain tracks the throttle, and a low-pass
// filter opens up with the revs, so the sound follows the
// drivetrain without any recorded samples.
//
// The loop is synthesized at the engine's idle speed, so a
// playback rate of 1.0 is idle and the redline is
// MaxRPM / IdleRPM (about 7.2 with the default params).
//
// All methods must be called from the thread the audio API is
// bound to (the UI / main thread), like the rest of the audio
// API.
type EngineSound struct {
	bus      audio.Bus
	media    audio.Media
	playback audio.Playback

	baseRPM float64
	maxRPM  float64
	volume  float64
	enabled bool

	playing bool
	paused  bool
	rate    float64
	gain    float64
}

// NewEngineSound synthesizes the loop and prepares the playback
// (not yet started) on a bus of its own. Call Start to begin.
func NewEngineSound(api audio.API, engine EngineParams, params SoundParams) *EngineSound {
	baseRPM := engine.IdleRPM
	if baseRPM <= 0 {
		baseRPM = 900
	}
	frames := synthesizeEngineLoop(baseRPM, engineSoundSampleRate)
	bus := api.CreateBus(audio.BusSettings{})
	media := api.CreateMedia(audio.MediaData{
		Frames:     frames,
		SampleRate: engineSoundSampleRate,
	})
	playback := api.CreatePlayback(bus, media, audio.PlaybackSettings{
		UseLowPassFilter: true,
	})
	playback.SetLooping(true)
	return &EngineSound{
		bus:      bus,
		media:    media,
		playback: playback,
		baseRPM:  baseRPM,
		maxRPM:   engine.MaxRPM,
		volume:   params.Volume,
		enabled:  params.Enabled,
		rate:     1,
	}
}

// Enabled reports whether the sound is switched on in the
// params.
func (s *EngineSound) Enabled() bool {
	return s.enabled
}

// ApplyParams applies new sound params live: the volume takes
// effect on the next Update, and disabling stops the playback
// (enabling does not start it; the caller starts it when the
// play view is active).
func (s *EngineSound) ApplyParams(params SoundParams) {
	s.volume = params.Volume
	s.enabled = params.Enabled
	if !s.enabled {
		s.Stop()
	}
}

// Start begins the loop from the beginning. It is a no-op when
// the sound is disabled or already playing.
func (s *EngineSound) Start() {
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
func (s *EngineSound) Stop() {
	if !s.playing {
		return
	}
	s.playback.Stop()
	s.playing = false
	s.paused = false
}

// Pause temporarily halts the loop (the escape menu), keeping
// the position. Resume continues it.
func (s *EngineSound) Pause() {
	if !s.playing || s.paused {
		return
	}
	s.playback.Pause()
	s.paused = true
}

// Resume continues a paused loop.
func (s *EngineSound) Resume() {
	if !s.playing || !s.paused {
		return
	}
	s.playback.Resume()
	s.paused = false
}

// Update advances the sound by one step: the playback rate
// follows the revs, the gain follows the throttle (with an idle
// floor, so the engine is audible at a standstill), and the
// low-pass cutoff opens with the revs. Rate and gain are
// smoothed so the fixed-step input changes do not zipper. It is
// a no-op unless the loop is playing and unpaused.
func (s *EngineSound) Update(elapsedSeconds, rpm, throttle float64) {
	if !s.playing || s.paused {
		return
	}
	targetRate := rpm / s.baseRPM
	targetRate = math.Min(math.Max(targetRate, 0.5), 8)
	targetGain := s.volume * (0.30 + 0.70*math.Min(math.Max(throttle, 0), 1))

	rateAlpha := 1 - math.Exp(-elapsedSeconds/0.02)
	gainAlpha := 1 - math.Exp(-elapsedSeconds/0.05)
	s.rate += (targetRate - s.rate) * rateAlpha
	s.gain += (targetGain - s.gain) * gainAlpha

	s.playback.SetPlaybackRate(float32(s.rate))
	s.playback.SetGain(float32(s.gain))
	if filter := s.playback.LowPassFilter(); filter != nil && s.maxRPM > 0 {
		frac := math.Min(math.Max(rpm/s.maxRPM, 0), 1)
		filter.SetFrequency(float32(500 + 5500*frac))
	}
}

// Release frees the playback, the media and the bus.
func (s *EngineSound) Release() {
	s.Stop()
	s.playback.Release()
	s.media.Release()
	s.bus.Release()
}

// engineCycleWave is the raw (pre-waveshaper) engine cycle
// waveform at cycle phase u in [0, 1): one power-pulse bump
// train layered over the once-per-revolution and pulse-rate
// fundamentals for body. The per-pulse amplitude variation
// keeps it from sounding mechanical; it repeats with the
// cycle, so anything built from it still tiles exactly.
func engineCycleWave(u float64) float64 {
	// Pulse-to-pulse amplitude variation, for a less mechanical
	// feel; it repeats with the loop, so it still tiles.
	variation := [4]float64{1.0, 0.93, 1.06, 0.96}

	pulse := u * 4
	p := int(pulse) % 4
	v := pulse - math.Floor(pulse)

	sin := math.Sin(math.Pi * v)
	bump := sin * sin * (1 - 0.55*v)
	body := 0.35*math.Sin(2*math.Pi*2*u) + 0.20*math.Sin(2*math.Pi*4*u)
	return 1.2*bump*variation[p] + body
}

// synthesizeEngineLoop renders one full engine cycle at the
// given base RPM: two revolutions of a four-cylinder
// four-stroke, i.e. four power pulses. Each pulse is a smooth
// bump (zero at both ends, so the loop wraps without a click),
// layered over the once-per-revolution and pulse-rate
// fundamentals for body. An octave copy of the same wave (the
// cycle phase run twice as fast) is mixed in at half
// amplitude as an overtone, and a tanh waveshaper adds the
// harmonics that make it growl. The octave layer has half the
// cycle period, so the loop still tiles exactly.
func synthesizeEngineLoop(baseRPM float64, sampleRate int) []audio.Frame {
	revHz := baseRPM / 60.0
	count := int(2.0/revHz*float64(sampleRate) + 0.5)
	if count < 1024 {
		count = 1024
	}

	samples := make([]float64, count)
	for i := range count {
		u := float64(i) / float64(count)
		octave := u * 2
		if octave >= 1 {
			octave -= 1
		}
		wave := engineCycleWave(u) + 0.5*engineCycleWave(octave)
		samples[i] = math.Tanh(2.2 * wave)
	}

	// Normalize by RMS, capping the peak.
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
