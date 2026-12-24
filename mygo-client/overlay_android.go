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
static jbyteArray systemThumbnail(JNIEnv *env,jobject receiver,jbyteArray uri,jbyteArray raw){
 jclass cls=(*env)->GetObjectClass(env,receiver);
 if(!cls)return NULL;
 jmethodID method=(*env)->GetMethodID(env,cls,"decodeSystemThumbnail","([B[B)[B");
 if(!method)return NULL;
 return (jbyteArray)(*env)->CallObjectMethod(env,receiver,method,uri,raw);
}
*/
import "C"
import (
	"context"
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

// 调用者固定在进入 JNI 时的线程，系统解码只处理内容 URI、超大图及特殊格式。
func nativePreview(env *C.JNIEnv, receiver C.jobject, uri C.jbyteArray) coverPreview {
	n := C.overlaySize(env, uri)
	if n <= 0 || n > 1<<20 {
		return coverPreview{}
	}
	buf := make([]byte, n)
	C.overlayRead(env, uri, (*C.jbyte)(unsafe.Pointer(&buf[0])), n)
	return mobilePreviews.load(context.Background(), string(buf), func(raw []byte) []byte {
		input := C.overlayBytes(env, (*C.jbyte)(unsafe.Pointer(unsafe.SliceData(raw))), C.jint(len(raw)))
		if input == 0 {
			return nil
		}
		out := C.systemThumbnail(env, receiver, uri, input)
		if out == 0 {
			return nil
		}
		size := C.overlaySize(env, out)
		if size <= 0 || size > coverInputLimit {
			return nil
		}
		data := make([]byte, size)
		C.overlayRead(env, out, (*C.jbyte)(unsafe.Pointer(&data[0])), size)
		return data
	})
}

//export Java_com_muses_player_core_media_playback_OverlayNative_accent
func Java_com_muses_player_core_media_playback_OverlayNative_accent(env *C.JNIEnv, receiver C.jobject, uri C.jbyteArray) C.jint {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	return C.jint(nativePreview(env, receiver, uri).accent)
}
