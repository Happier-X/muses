package main

import (
	"errors"
	"io"
	"slices"
	"testing"
	"time"
)

type testPCMOutput struct {
	playing  bool
	closed   int
	volume   float64
	position time.Duration
}

func (p *testPCMOutput) Play()                   { p.playing = true }
func (p *testPCMOutput) Pause()                  { p.playing = false }
func (p *testPCMOutput) Close()                  { p.closed++ }
func (p *testPCMOutput) Position() time.Duration { return p.position }
func (p *testPCMOutput) setVolume(v float64)     { p.volume = v }

func TestPCMFlush(t *testing.T) {
	var outputs []*testPCMOutput
	s := newPCMSession(48000, 2, func(p *androidPCM) pcmOutput {
		o := &testPCMOutput{volume: 1}
		outputs = append(outputs, o)
		return o
	})
	ok := func() error { return nil }
	s.control(pcmPlay)
	s.setVolume(0.375)
	old := s.stream
	if s.write([]byte{1, 0, 2, 0}, ok) != 4 {
		t.Fatal("写入失败")
	}
	s.control(pcmFlush)
	if s.stream == old || s.stream.used != 0 || outputs[0].closed != 1 || !outputs[1].playing || outputs[1].volume != 0.375 {
		t.Fatal("切换后必须清除旧数据并保持音量和播放状态")
	}
	if old.write([]byte{1, 0, 2, 0}) != 0 {
		t.Fatal("旧流应停止接收数据")
	}
	s.control(pcmPause)
	s.control(pcmFlush)
	if outputs[2].playing || outputs[2].volume != 0.375 {
		t.Fatal("暂停时清空不能自动播放")
	}
	outputs[2].position = time.Second
	if s.write([]byte{0, 0, 0, 0}, func() error { return errors.New("设备已关闭") }) != -1 {
		t.Fatal("未上报输出失败")
	}
	s.control(pcmRelease)
	s.control(pcmRelease)
	s.control(pcmFlush)
	if outputs[2].closed != 1 || len(outputs) != 3 || s.position() != 0 || s.write(nil, ok) != -1 {
		t.Fatal("释放后不可再次打开或写入")
	}
}

func TestPCMBufferWrap(t *testing.T) {
	p := newAndroidPCM(10, 2)
	if p.write([]byte{1, 0, 2}) != 0 {
		t.Fatal("不完整的帧不应写入")
	}
	if p.write([]byte{1, 0, 2, 0, 3, 0, 4, 0, 5, 0, 6, 0}) != 8 {
		t.Fatal("只接收容量范围内的完整帧")
	}
	if p.write([]byte{9, 0, 9, 0}) != 0 {
		t.Fatal("满缓冲应返回零")
	}
	buf := make([]float32, 4)
	if n, err := p.Read(buf[:3]); n != 3 || err != nil || buf[2] != 3.0/32768 {
		t.Fatal(n, err, buf)
	}
	if p.write([]byte{5, 0, 6, 0}) != 4 {
		t.Fatal("回绕写入失败")
	}
	p.end()
	n, err := p.Read(buf)
	if n != 3 || err != io.EOF || !slices.Equal(buf[:3], []float32{4.0 / 32768, 5.0 / 32768, 6.0 / 32768}) {
		t.Fatal(n, err, buf)
	}
}

func TestPCMDrainWake(t *testing.T) {
	s := newPCMSession(44100, 1, func(*androidPCM) pcmOutput { return &testPCMOutput{} })
	defer s.control(pcmRelease)
	stream := s.stream
	done := make(chan error, 1)
	go func() { _, err := stream.Read(make([]float32, 16)); done <- err }()
	s.control(pcmDrain)
	select {
	case err := <-done:
		if err != io.EOF {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("解码器仍在等待数据")
	}
}

func TestPCMChannelMapping(t *testing.T) {
	for _, tc := range []struct {
		channels int
		src      []byte
		want     []float32
	}{
		{1, []byte{0, 128}, []float32{-1}},
		{2, []byte{0, 64, 0, 192}, []float32{0.5, -0.5}},
		{4, []byte{0, 64, 0, 192, 0, 64, 0, 64}, []float32{0.5, -0.25}},
	} {
		p := newAndroidPCM(48000, tc.channels)
		if p.write(tc.src) != len(tc.src) {
			t.Fatal(tc)
		}
		p.end()
		buf := make([]float32, p.Channels())
		if n, err := p.Read(buf); n != len(tc.want) || err != io.EOF || !slices.Equal(buf, tc.want) {
			t.Fatal(n, err, buf)
		}
	}
}
