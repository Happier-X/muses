package main

import (
	"encoding/binary"
	"io"
	"muses/mygo-client/internal/contract"
	"sync"
	"time"
)

func newAndroidPCM(rate, inputs int) *androidPCM {
	channels := min(inputs, 2)
	return &androidPCM{rate: rate, inputChannels: inputs, channels: channels, ready: sync.NewCond(&sync.Mutex{}), buffer: make([]float32, max(1, rate/contract.PCMBufferDivisor)*channels)}
}

// Media3 产出 PCM，MyGo 的解码协程从有界缓冲读取，JNI 写入保持非阻塞。
type androidPCM struct {
	rate, inputChannels, channels int
	ready                         *sync.Cond
	buffer                        []float32
	head, used                    int
	ended                         bool
}

func (p *androidPCM) SampleRate() int       { return p.rate }
func (p *androidPCM) Channels() int         { return p.channels }
func (*androidPCM) Len() int64              { return -1 }
func (*androidPCM) SetPosition(int64) error { return nil }

func (p *androidPCM) Read(dst []float32) (int, error) {
	p.ready.L.Lock()
	defer p.ready.L.Unlock()
	for p.used == 0 && !p.ended {
		p.ready.Wait()
	}
	n := min(len(dst), p.used)
	first := copy(dst[:n], p.buffer[p.head:])
	copy(dst[first:n], p.buffer)
	p.head = (p.head + n) % len(p.buffer)
	p.used -= n
	if p.used == 0 && p.ended {
		return n, io.EOF
	}
	return n, nil
}

func (p *androidPCM) end() {
	p.ready.L.Lock()
	p.ended = true
	p.ready.Signal()
	p.ready.L.Unlock()
}

func (p *androidPCM) write(src []byte) int {
	p.ready.L.Lock()
	defer p.ready.L.Unlock()
	if p.ended {
		return 0
	}
	inputFrame := p.inputChannels * contract.PCMBytes
	frames := min(len(src)/inputFrame, (len(p.buffer)-p.used)/p.channels)
	tail := (p.head + p.used) % len(p.buffer)
	for frame := range frames {
		input := src[frame*inputFrame:]
		left := pcm16(input)
		if p.channels == 1 {
			p.buffer[tail] = left
			tail = (tail + 1) % len(p.buffer)
			continue
		}
		right := pcm16(input[2:])
		// 保留多声道的中置和环绕信号，避免只截取前两个声道。
		if p.inputChannels > 2 {
			var mixed float32
			for channel := 2; channel < p.inputChannels; channel++ {
				mixed += pcm16(input[channel*2:])
			}
			mixed /= float32(p.inputChannels - 2)
			left, right = left*0.75+mixed*0.25, right*0.75+mixed*0.25
		}
		p.buffer[tail], p.buffer[tail+1] = left, right
		tail = (tail + 2) % len(p.buffer)
	}
	p.used += frames * p.channels
	if frames > 0 {
		p.ready.Signal()
	}
	return frames * inputFrame
}

func pcm16(src []byte) float32 {
	return float32(int16(binary.LittleEndian.Uint16(src))) / 32768
}

type pcmOutput interface {
	Play()
	Pause()
	Close()
	Position() time.Duration
	setVolume(float64)
}

const (
	pcmPlay    = contract.PCMPlay
	pcmPause   = contract.PCMPause
	pcmDrain   = contract.PCMDrain
	pcmRelease = contract.PCMRelease
	pcmFlush   = contract.PCMFlush
)

// 一个输出句柄跨越多次拖动和切歌。清空时替换解码器，旧读取者只能读到旧缓冲。
type pcmSession struct {
	mu      sync.Mutex
	stream  *androidPCM
	output  pcmOutput
	create  func(*androidPCM) pcmOutput
	volume  float64
	playing bool
}

func newPCMSession(rate, channels int, create func(*androidPCM) pcmOutput) *pcmSession {
	p := newAndroidPCM(rate, channels)
	return &pcmSession{stream: p, output: create(p), create: create, volume: 1}
}

func (s *pcmSession) control(action int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.output == nil {
		return
	}
	switch action {
	case pcmPlay:
		s.playing = true
		s.output.Play()
	case pcmPause:
		s.playing = false
		s.output.Pause()
	case pcmDrain:
		s.stream.end()
	case pcmRelease, pcmFlush:
		s.stream.end()
		s.output.Close()
		s.output = nil
		if action == pcmFlush {
			s.stream = newAndroidPCM(s.stream.rate, s.stream.inputChannels)
			s.output = s.create(s.stream)
			s.output.setVolume(s.volume)
			if s.playing {
				s.output.Play()
			}
		}
	}
}

func (s *pcmSession) setVolume(v float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.output != nil {
		s.volume = v
		s.output.setVolume(v)
	}
}

func (s *pcmSession) position() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.output == nil {
		return 0
	}
	return s.output.Position()
}

func (s *pcmSession) write(src []byte, outputErr func() error) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.output == nil || s.output.Position() > 0 && outputErr() != nil {
		return -1
	}
	return s.stream.write(src)
}
