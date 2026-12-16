package main

/*
#include <jni.h>
#include <stddef.h>
static inline void *pcmAddress(JNIEnv *env, jobject buffer, jint offset, jint size) {
	jlong capacity = (*env)->GetDirectBufferCapacity(env, buffer);
	if (offset < 0 || size < 0 || (jlong)offset + size > capacity) return NULL;
	char *data = (*env)->GetDirectBufferAddress(env, buffer);
	return data == NULL ? NULL : data + offset;
}
*/
import "C"

import (
	"encoding/binary"
	"io"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/egoist/mygo/audio"
)

// Media3 产出 PCM，MyGo 的解码协程从有界缓冲读取，JNI 写入保持非阻塞。
type androidPCM struct {
	rate, inputChannels, channels int
	ready                         *sync.Cond
	buffer                        []float32
	ended                         bool
}

func (p *androidPCM) SampleRate() int        { return p.rate }
func (p *androidPCM) Channels() int          { return p.channels }
func (*androidPCM) Len() int64               { return -1 }
func (*androidPCM) SetPosition(int64) error { return nil }

func (p *androidPCM) Read(dst []float32) (int, error) {
	p.ready.L.Lock()
	defer p.ready.L.Unlock()
	for len(p.buffer) == 0 && !p.ended {
		p.ready.Wait()
	}
	n := copy(dst, p.buffer)
	copy(p.buffer, p.buffer[n:])
	p.buffer = p.buffer[:len(p.buffer)-n]
	if len(p.buffer) == 0 && p.ended {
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
	inputFrame := p.inputChannels * 2
	frames := min(len(src)/inputFrame, (cap(p.buffer)-len(p.buffer))/p.channels)
	for frame := range frames {
		input := src[frame*inputFrame:]
		left := pcm16(input)
		if p.channels == 1 {
			p.buffer = append(p.buffer, left)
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
		p.buffer = append(p.buffer, left, right)
	}
	if frames > 0 {
		p.ready.Signal()
	}
	return frames * inputFrame
}

func pcm16(src []byte) float32 {
	return float32(int16(binary.LittleEndian.Uint16(src))) / 32768
}

type androidAudioTrack struct {
	pcm    *androidPCM
	player *audio.Player
}

var androidAudioTracks sync.Map
var nextAndroidAudioTrack atomic.Int64

func androidTrack(id C.jlong) *androidAudioTrack {
	track, _ := androidAudioTracks.Load(id)
	result, _ := track.(*androidAudioTrack)
	return result
}

//export Java_dev_mygo_MusesPcm_open
func Java_dev_mygo_MusesPcm_open(env *C.JNIEnv, class C.jclass, rate C.jint, channels C.jint) C.jlong {
	if rate <= 0 || channels <= 0 {
		return 0
	}
	pcm := &androidPCM{
		rate:          int(rate),
		inputChannels: int(channels),
		channels:      min(2, int(channels)),
		ready:         sync.NewCond(&sync.Mutex{}),
	}
	pcm.buffer = make([]float32, 0, pcm.rate/5*pcm.channels)
	id := C.jlong(nextAndroidAudioTrack.Add(1))
	androidAudioTracks.Store(id, &androidAudioTrack{pcm: pcm, player: audio.NewPlayer(pcm)})
	return id
}

//export Java_dev_mygo_MusesPcm_write
func Java_dev_mygo_MusesPcm_write(env *C.JNIEnv, class C.jclass, id C.jlong, buffer C.jobject, offset C.jint, size C.jint) C.jint {
	track := androidTrack(id)
	address := C.pcmAddress(env, buffer, offset, size)
	if track == nil || address == nil {
		return -1
	}
	if track.player.Position() > 0 && audio.Err() != nil {
		return -1
	}
	return C.jint(track.pcm.write(unsafe.Slice((*byte)(address), int(size))))
}

//export Java_dev_mygo_MusesPcm_positionUs
func Java_dev_mygo_MusesPcm_positionUs(env *C.JNIEnv, class C.jclass, id C.jlong) C.jlong {
	if track := androidTrack(id); track != nil {
		return C.jlong(track.player.Position().Microseconds())
	}
	return 0
}

//export Java_dev_mygo_MusesPcm_control
func Java_dev_mygo_MusesPcm_control(env *C.JNIEnv, class C.jclass, id C.jlong, action C.jint) {
	track := androidTrack(id)
	if track == nil {
		return
	}
	switch action {
	case 0:
		track.player.Play()
	case 1:
		track.player.Pause()
	case 2:
		track.pcm.end()
	case 3:
		androidAudioTracks.Delete(id)
		track.pcm.end()
		track.player.Close()
	}
}

//export Java_dev_mygo_MusesPcm_volume
func Java_dev_mygo_MusesPcm_volume(env *C.JNIEnv, class C.jclass, id C.jlong, volume C.jfloat) {
	if track := androidTrack(id); track != nil {
		track.player.SetVolume(float64(volume))
	}
}
