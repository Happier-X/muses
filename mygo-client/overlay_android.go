package main

/*
#include <jni.h>
static jint overlaySize(JNIEnv *env,jbyteArray src){return (*env)->GetArrayLength(env,src);}
static void overlayRead(JNIEnv *env,jbyteArray src,jbyte* dst,jint size){(*env)->GetByteArrayRegion(env,src,0,size,dst);}
static jbyteArray overlayBytes(JNIEnv *env,jbyte* src,jint size){
 jbyteArray dst=(*env)->NewByteArray(env,size);
 if(dst && size)(*env)->SetByteArrayRegion(env,dst,0,size,src);
 return dst;
}
static void *overlayBuffer(JNIEnv *env,jobject buf,jint size){
 if((*env)->GetDirectBufferCapacity(env,buf)<size)return NULL;
 return (*env)->GetDirectBufferAddress(env,buf);
}
static void overlayPixels(JNIEnv *env,jintArray src,jint* dst,jint size){
 (*env)->GetIntArrayRegion(env,src,0,size,dst);
}
*/
import "C"
import (
	"encoding/json"
	"image"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"
)

var overlayHandles sync.Map
var overlayID atomic.Int64

//export Java_com_muses_player_core_media_playback_OverlayNative_prepare
func Java_com_muses_player_core_media_playback_OverlayNative_prepare(env *C.JNIEnv, receiver C.jobject, payload C.jbyteArray) C.jbyteArray {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	n := C.overlaySize(env, payload)
	if n <= 0 || n > 1<<20 {
		return C.overlayBytes(env, nil, 0)
	}
	data := make([]byte, n)
	C.overlayRead(env, payload, (*C.jbyte)(unsafe.Pointer(&data[0])), n)
	var spec overlaySpec
	if json.Unmarshal(data, &spec) != nil {
		return C.overlayBytes(env, nil, 0)
	}
	frame := newOverlayFrame(spec)
	if frame == nil {
		return C.overlayBytes(env, nil, 0)
	}
	id := overlayID.Add(1)
	result, _ := json.Marshal(struct {
		ID int64
		*overlayFrame
	}{id, frame})
	overlayHandles.Store(id, frame)
	return C.overlayBytes(env, (*C.jbyte)(unsafe.Pointer(&result[0])), C.jint(len(result)))
}

//export Java_com_muses_player_core_media_playback_OverlayNative_paint
func Java_com_muses_player_core_media_playback_OverlayNative_paint(env *C.JNIEnv, receiver C.jobject, id C.jlong, buf C.jobject, position, elapsed C.jlong) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	value, ok := overlayHandles.Load(int64(id))
	if !ok {
		return
	}
	f := value.(*overlayFrame)
	size := 4 * f.Width * f.Height
	ptr := C.overlayBuffer(env, buf, C.jint(size))
	if ptr == nil {
		return
	}
	dst := image.RGBA{Pix: unsafe.Slice((*byte)(ptr), size), Stride: f.Width * 4, Rect: image.Rect(0, 0, f.Width, f.Height)}
	f.draw(&dst, int64(position), int64(elapsed))
}

//export Java_com_muses_player_core_media_playback_OverlayNative_release
func Java_com_muses_player_core_media_playback_OverlayNative_release(env *C.JNIEnv, receiver C.jobject, id C.jlong) {
	overlayHandles.Delete(int64(id))
}

//export Java_com_muses_player_core_media_playback_OverlayNative_accent
func Java_com_muses_player_core_media_playback_OverlayNative_accent(env *C.JNIEnv, receiver C.jobject, src C.jintArray, w, h C.jint) C.jint {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if w <= 0 || h <= 0 || w > 4096 || h > 4096 || w*h > 1<<20 {
		return 0
	}
	img := image.NewNRGBA(image.Rect(0, 0, int(w), int(h)))
	C.overlayPixels(env, src, (*C.jint)(unsafe.Pointer(&img.Pix[0])), w*h)
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+2] = img.Pix[i+2], img.Pix[i]
	}
	tint := sampleCoverColor(img).tint
	if !tint.IsSet() {
		return -1
	}
	return C.jint(0xff000000 | uint32(tint.R)<<16 | uint32(tint.G)<<8 | uint32(tint.B))
}
