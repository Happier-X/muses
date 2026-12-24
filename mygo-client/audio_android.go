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
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/egoist/mygo/audio"
)

type myGoPCMOutput struct{ *audio.Player }

func (o myGoPCMOutput) setVolume(v float64) { o.SetVolume(v) }

var androidAudioTracks sync.Map
var nextAndroidAudioTrack atomic.Int64

func androidTrack(id C.jlong) *pcmSession {
	track, _ := androidAudioTracks.Load(id)
	result, _ := track.(*pcmSession)
	return result
}

//export Java_dev_mygo_MusesPcm_open
func Java_dev_mygo_MusesPcm_open(env *C.JNIEnv, class C.jclass, rate C.jint, channels C.jint) C.jlong {
	if rate <= 0 || channels <= 0 {
		return 0
	}
	id := C.jlong(nextAndroidAudioTrack.Add(1))
	androidAudioTracks.Store(id, newPCMSession(int(rate), int(channels), func(p *androidPCM) pcmOutput { return myGoPCMOutput{audio.NewPlayer(p)} }))
	return id
}

//export Java_dev_mygo_MusesPcm_write
func Java_dev_mygo_MusesPcm_write(env *C.JNIEnv, class C.jclass, id C.jlong, buffer C.jobject, offset C.jint, size C.jint) C.jint {
	track := androidTrack(id)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	address := C.pcmAddress(env, buffer, offset, size)
	if track == nil || address == nil {
		return -1
	}
	return C.jint(track.write(unsafe.Slice((*byte)(address), int(size)), audio.Err))
}

//export Java_dev_mygo_MusesPcm_positionUs
func Java_dev_mygo_MusesPcm_positionUs(env *C.JNIEnv, class C.jclass, id C.jlong) C.jlong {
	if track := androidTrack(id); track != nil {
		return C.jlong(track.position().Microseconds())
	}
	return 0
}

//export Java_dev_mygo_MusesPcm_control
func Java_dev_mygo_MusesPcm_control(env *C.JNIEnv, class C.jclass, id C.jlong, action C.jint) {
	track := androidTrack(id)
	if track == nil {
		return
	}
	if action == pcmRelease {
		androidAudioTracks.Delete(id)
	}
	track.control(int(action))
}

//export Java_dev_mygo_MusesPcm_volume
func Java_dev_mygo_MusesPcm_volume(env *C.JNIEnv, class C.jclass, id C.jlong, volume C.jfloat) {
	if track := androidTrack(id); track != nil {
		track.setVolume(float64(volume))
	}
}
