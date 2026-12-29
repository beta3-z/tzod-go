package client

import (
	"bytes"
	"io"
	"io/fs"
	"math"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/hajimehoshi/ebiten/v2/audio"
	"github.com/hajimehoshi/ebiten/v2/audio/vorbis"
	"github.com/hajimehoshi/ebiten/v2/audio/wav"

	"tzod/internal/sim"
)

const (
	sampleRate   = 44100
	maxVoices    = 48
	fullVolume   = 70   // distance at which a sound is as loud as it can be
	silentBeyond = 1600 // distance at which a sound is not played
)

// soundBank plays sounds of the world around the listener.
type soundBank struct {
	ctx      *audio.Context
	sounds   map[string][]int16 // mono
	listener sim.Vec2
	volume   float32

	voices []*voice
	recent map[string]int // how many copies have started on this tick
	music  *audio.Player
}

func loadSounds(data fs.FS) (*soundBank, error) {
	b := &soundBank{ctx: audio.NewContext(sampleRate), sounds: map[string][]int16{}, recent: map[string]int{}}
	err := fs.WalkDir(data, "sounds", func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(file) != ".wav" {
			return err
		}
		raw, err := fs.ReadFile(data, file)
		if err != nil {
			return err
		}
		stream, err := wav.DecodeWithSampleRate(sampleRate, bytes.NewReader(raw))
		if err != nil {
			return err
		}
		pcm, err := io.ReadAll(stream) // 16 bit stereo
		if err != nil {
			return err
		}
		samples := make([]int16, len(pcm)/4)
		for i := range samples {
			l := int(int16(uint16(pcm[4*i]) | uint16(pcm[4*i+1])<<8))
			r := int(int16(uint16(pcm[4*i+2]) | uint16(pcm[4*i+3])<<8))
			samples[i] = int16((l + r) / 2)
		}
		b.sounds[strings.TrimSuffix(strings.TrimPrefix(file, "sounds/"), ".wav")] = samples
		return nil
	})
	return b, err
}

func (b *soundBank) startMusic(data fs.FS, volume float32) error {
	raw, err := fs.ReadFile(data, "music/default.ogg")
	if err != nil {
		return err
	}
	stream, err := vorbis.DecodeWithSampleRate(sampleRate, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	if b.music, err = b.ctx.NewPlayer(audio.NewInfiniteLoop(stream, stream.Length())); err != nil {
		return err
	}
	b.music.SetVolume(float64(volume))
	b.music.Play()
	return nil
}

func (b *soundBank) setMusicVolume(volume float32) {
	if b.music != nil {
		b.music.SetVolume(float64(volume))
	}
}

// voice is one playing sound. Its methods do nothing on nil.
type voice struct {
	bank   *soundBank
	player *audio.Player

	mu          sync.Mutex
	samples     []int16
	at          float64
	pitch       float64
	left, right float32
	loop, done  bool
}

// Read mixes the sound with the current pitch, volume and direction.
func (v *voice) Read(out []byte) (int, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	n := len(out) / 4
	for i := range n {
		at := int(v.at)
		if at >= len(v.samples) {
			if !v.loop {
				v.done = true
			}
			if v.done || len(v.samples) == 0 {
				return i * 4, io.EOF
			}
			v.at -= float64(len(v.samples))
			at = int(v.at)
		}
		s := float32(v.samples[at])
		l, r := uint16(int16(s*v.left)), uint16(int16(s*v.right))
		out[4*i], out[4*i+1], out[4*i+2], out[4*i+3] = byte(l), byte(l>>8), byte(r), byte(r>>8)
		v.at += v.pitch
	}
	return n * 4, nil
}

// gain returns the loudness of a point for both ears.
func (b *soundBank) gain(pos sim.Vec2, volume float32) (left, right float32) {
	d := pos.Sub(b.listener)
	dist := d.Len()
	if dist > silentBeyond {
		return 0, 0
	}
	volume *= b.volume * fullVolume / max(fullVolume, dist) * (1 - dist/silentBeyond)
	pan := float32(math.Tanh(float64(d.X / 400)))
	return volume * min(1, 1-pan*0.7), volume * min(1, 1+pan*0.7)
}

func (b *soundBank) start(name string, pos sim.Vec2, volume float32, loop bool) *voice {
	samples := b.sounds[name]
	if len(samples) == 0 || len(b.voices) >= maxVoices {
		return nil
	}
	v := &voice{bank: b, samples: samples, pitch: 1, loop: loop}
	v.left, v.right = b.gain(pos, volume)
	player, err := b.ctx.NewPlayer(v)
	if err != nil {
		return nil
	}
	player.SetBufferSize(50 * time.Millisecond)
	player.Play()
	v.player = player
	b.voices = append(b.voices, v)
	return v
}

// play starts a sound that ends by itself.
func (b *soundBank) play(name string, pos sim.Vec2) {
	const maxCopies = 3
	if pos.Sub(b.listener).Len() > silentBeyond || b.recent[name] >= maxCopies {
		return
	}
	b.recent[name]++
	b.start(name, pos, 1, false)
}

// loop starts a silent endless sound. It must be moved and stopped.
func (b *soundBank) loop(name string) *voice { return b.start(name, sim.Vec2{}, 0, true) }

// keep starts or stops an endless sound when needed.
func (b *soundBank) keep(v **voice, on bool, name string, pos sim.Vec2, volume, pitch float32) {
	if !on {
		(*v).stop()
		*v = nil
		return
	}
	if *v == nil {
		*v = b.loop(name)
	}
	(*v).move(pos, volume, pitch)
}

func (v *voice) move(pos sim.Vec2, volume, pitch float32) {
	if v == nil {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.left, v.right = v.bank.gain(pos, volume)
	v.pitch = float64(pitch)
}

func (v *voice) stop() {
	if v == nil {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.done, v.loop = true, false
	v.at = float64(len(v.samples))
}

// step forgets the sounds that have ended.
func (b *soundBank) step() {
	clear(b.recent)
	kept := b.voices[:0]
	for _, v := range b.voices {
		if v.player.IsPlaying() {
			kept = append(kept, v)
		} else {
			v.player.Close()
		}
	}
	clear(b.voices[len(kept):])
	b.voices = kept
}

func (b *soundBank) stopAll() {
	for _, v := range b.voices {
		v.stop()
	}
}
