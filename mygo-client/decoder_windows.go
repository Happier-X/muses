package main

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"syscall"
)

const decodedSampleRate = 48000

var errInvalidDecoderInput = errors.New("音源地址无效")

type decodedTrack struct {
	ctx      context.Context
	cancel   context.CancelFunc
	binary   string
	input    string
	protocol string
	frame    int64
	pipe     io.ReadCloser
	cmd      *exec.Cmd
	buffer   []byte
	eof      bool
	failed   atomic.Bool
}

func newDecodedTrack(kind, input string) (*decodedTrack, error) {
	protocol := "file,pipe"
	if kind == "http" {
		address, err := url.Parse(input)
		if err != nil || address.Host == "" || (address.Scheme != "http" && address.Scheme != "https") {
			return nil, errInvalidDecoderInput
		}
		protocol = "http,https,tcp,tls,crypto,pipe"
	} else if kind != "file" || !filepath.IsAbs(input) {
		return nil, errInvalidDecoderInput
	}
	app, err := os.Executable()
	if err != nil {
		return nil, err
	}
	binary := filepath.Join(filepath.Dir(app), "decoder", "ffmpeg.exe")
	if _, err := os.Stat(binary); errors.Is(err, os.ErrNotExist) {
		binary, err = exec.LookPath("ffmpeg.exe")
		if err != nil {
			return nil, errors.New("找不到 FFmpeg 解码器")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &decodedTrack{ctx: ctx, cancel: cancel, binary: binary, input: input, protocol: protocol}, nil
}

func (*decodedTrack) SampleRate() int { return decodedSampleRate }
func (*decodedTrack) Channels() int   { return 2 }
func (*decodedTrack) Len() int64      { return -1 }

func (d *decodedTrack) start() error {
	args := []string{"-nostdin", "-v", "error", "-xerror", "-protocol_whitelist", d.protocol}
	if d.protocol != "file,pipe" {
		args = append(args, "-rw_timeout", "10000000", "-tls_verify", "1")
	}
	if d.frame > 0 {
		seconds := float64(d.frame) / decodedSampleRate
		args = append(args, "-ss", strconv.FormatFloat(seconds, 'f', 6, 64))
	}
	args = append(args, "-i", d.input, "-map", "0:a:0", "-ac", "2", "-ar", strconv.Itoa(decodedSampleRate), "-f", "f32le", "pipe:1")
	cmd := exec.CommandContext(d.ctx, d.binary, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		pipe.Close()
		return err
	}
	d.cmd, d.pipe = cmd, pipe
	return nil
}

func (d *decodedTrack) finish(stop bool) error {
	if d.cmd == nil {
		return nil
	}
	if stop {
		_ = d.cmd.Process.Kill()
		_ = d.pipe.Close()
	}
	err := d.cmd.Wait()
	d.cmd, d.pipe = nil, nil
	return err
}

func (d *decodedTrack) Read(samples []float32) (int, error) {
	if d.eof {
		return 0, io.EOF
	}
	if d.pipe == nil {
		if err := d.start(); err != nil {
			d.failed.Store(true)
			d.eof = true
			return 0, err
		}
	}
	size := len(samples) / 2 * 8
	if cap(d.buffer) < size {
		d.buffer = make([]byte, size)
	}
	buffer := d.buffer[:size]
	read, err := io.ReadFull(d.pipe, buffer)
	for i := range read / 8 * 2 {
		samples[i] = math.Float32frombits(binary.LittleEndian.Uint32(buffer[i*4:]))
	}
	if err != nil {
		waitErr := d.finish(false)
		if waitErr != nil || read%8 != 0 || (err != io.EOF && err != io.ErrUnexpectedEOF) {
			d.failed.Store(true)
		}
		d.eof = true
		err = io.EOF
	}
	return read / 8 * 2, err
}

func (d *decodedTrack) SetPosition(frame int64) error {
	_ = d.finish(true)
	d.frame = frame
	d.eof = false
	return nil
}

func (d *decodedTrack) Close() error {
	d.cancel()
	_ = d.finish(true)
	return nil
}
