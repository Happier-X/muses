package main

/*
#cgo LDFLAGS: -ljnigraphics
#include <android/bitmap.h>
#include <jni.h>
#include <sys/system_properties.h>
static int focusProperty(int version, char *out){
 return __system_property_get(version ? "ro.mi.os.version.name" : "ro.product.manufacturer",out);
}
static jint overlaySize(JNIEnv *env,jbyteArray src){return (*env)->GetArrayLength(env,src);}
static void overlayRead(JNIEnv *env,jbyteArray src,jbyte* dst,jint size){(*env)->GetByteArrayRegion(env,src,0,size,dst);}
static jbyteArray overlayBytes(JNIEnv *env,jbyte* src,jint size){
 jbyteArray dst=(*env)->NewByteArray(env,size);
 if(dst && size)(*env)->SetByteArrayRegion(env,dst,0,size,src);
 return dst;
}
static void *overlayPixels(JNIEnv *env,jobject bitmap,int width,int height,int *stride){
 AndroidBitmapInfo info;
 if(AndroidBitmap_getInfo(env,bitmap,&info)!=ANDROID_BITMAP_RESULT_SUCCESS ||
    info.format!=ANDROID_BITMAP_FORMAT_RGBA_8888 || info.width!=width || info.height!=height ||
    info.stride<width*4 || info.stride>0x7fffffff/height)return NULL;
 void *pixels=NULL;
 if(AndroidBitmap_lockPixels(env,bitmap,&pixels)!=ANDROID_BITMAP_RESULT_SUCCESS)return NULL;
 *stride=(int)info.stride;
 return pixels;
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
	"muses/mygo-client/internal/contract"
	mediaplan "muses/mygo-client/internal/metadata"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"
)

var overlayHandles sync.Map
var overlayID atomic.Int64

var overlayTimelines sync.Map
var notificationTimelines sync.Map

type activeOverlayFrame struct {
	frame    *overlayFrame
	timeline *overlayTimeline
}

//export Java_com_muses_player_core_media_playback_OverlayNative_open
func Java_com_muses_player_core_media_playback_OverlayNative_open(env *C.JNIEnv, receiver C.jobject, service, page C.jbyteArray, notification C.jboolean) C.jlong {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	n, m := C.overlaySize(env, service), C.overlaySize(env, page)
	if n <= 0 || m < 0 || int64(n)+int64(m) > 32<<20 {
		return 0
	}
	data := make([]byte, max(n, m))
	C.overlayRead(env, service, (*C.jbyte)(unsafe.Pointer(&data[0])), n)
	if notification != 0 {
		lines, err := decodeNotificationSnapshot(data[:n])
		if err != nil || len(lines) == 0 || m != 0 {
			return 0
		}
		id := overlayID.Add(1)
		notificationTimelines.Store(id, lines)
		return C.jlong(id)
	}
	fallback, err := decodeOverlaySnapshot(data[:n])
	if err != nil {
		return 0
	}
	var shared overlayDocument
	if m > 0 {
		C.overlayRead(env, page, (*C.jbyte)(unsafe.Pointer(&data[0])), m)
		shared, err = decodeOverlaySnapshot(data[:m])
		if err != nil {
			return 0
		}
	}
	doc := chooseOverlayDocument(fallback.SongID, shared, fallback)
	if fallback.SongID == "" && len(doc.Lines) == 0 {
		return 0
	}
	id := overlayID.Add(1)
	overlayTimelines.Store(id, &overlayTimeline{doc: doc, line: -1})
	return C.jlong(id)
}

//export Java_com_muses_player_core_media_playback_OverlayNative_update
func Java_com_muses_player_core_media_playback_OverlayNative_update(env *C.JNIEnv, receiver C.jobject, id, position, now C.jlong, playing, translation C.jboolean, installed, screen C.jint, density, scaled C.jfloat, size C.jint, color C.jlong, accent C.jint, controls, editing C.jboolean) C.jlong {
	value, ok := overlayTimelines.Load(int64(id))
	if !ok {
		return 0
	}
	layout := contract.OverlayInput{
		Width: int32(screen), Density: float64(density), Scaled: float64(scaled), Size: int32(size),
		Color: int64(color), Accent: int64(uint32(accent)), Controls: controls != 0, Editing: editing != 0,
	}
	return C.jlong(value.(*overlayTimeline).update(int64(position), int64(now), playing != 0, translation != 0, int(installed), layout))
}

//export Java_com_muses_player_core_media_playback_OverlayNative_prepare
func Java_com_muses_player_core_media_playback_OverlayNative_prepare(env *C.JNIEnv, receiver C.jobject, session, revision C.jlong) C.jbyteArray {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	value, ok := overlayTimelines.Load(int64(session))
	if !ok {
		return C.overlayBytes(env, nil, 0)
	}
	timeline := value.(*overlayTimeline)
	spec, ok := timeline.frameSpec(int64(revision))
	if !ok {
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
	overlayHandles.Store(id, activeOverlayFrame{frame, timeline})
	return C.overlayBytes(env, (*C.jbyte)(unsafe.Pointer(&result[0])), C.jint(len(result)))
}

//export Java_com_muses_player_core_media_playback_OverlayNative_paint
func Java_com_muses_player_core_media_playback_OverlayNative_paint(env *C.JNIEnv, receiver C.jobject, id C.jlong, bitmap C.jobject, now C.jlong) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	value, ok := overlayHandles.Load(int64(id))
	if !ok {
		return
	}
	active := value.(activeOverlayFrame)
	f := active.frame
	if f.Width <= 0 || f.Height <= 0 {
		return
	}
	var stride C.int
	ptr := C.overlayPixels(env, bitmap, C.int(f.Width), C.int(f.Height), &stride)
	if ptr == nil {
		return
	}
	defer C.AndroidBitmap_unlockPixels(env, bitmap)
	dst := image.RGBA{Pix: unsafe.Slice((*byte)(ptr), int(stride)*f.Height), Stride: int(stride), Rect: image.Rect(0, 0, f.Width, f.Height)}
	position, elapsed := active.timeline.clock(int64(now))
	f.draw(&dst, position, elapsed)
}

//export Java_com_muses_player_core_media_playback_OverlayNative_release
func Java_com_muses_player_core_media_playback_OverlayNative_release(env *C.JNIEnv, receiver C.jobject, id C.jlong) {
	gestures.Delete(int64(id))
	overlayHandles.Delete(int64(id))
	overlayTimelines.Delete(int64(id))
	notificationTimelines.Delete(int64(id))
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

//export Java_com_muses_player_core_media_playback_OverlayNative_lineIndex
func Java_com_muses_player_core_media_playback_OverlayNative_lineIndex(env *C.JNIEnv, receiver C.jobject, id, position C.jlong) C.jint {
	if value, ok := notificationTimelines.Load(int64(id)); ok {
		return C.jint(value.(notificationTimeline).lineIndex(int64(position)))
	}
	return -1
}

//export Java_com_muses_player_core_media_playback_OverlayNative_lineText
func Java_com_muses_player_core_media_playback_OverlayNative_lineText(env *C.JNIEnv, receiver C.jobject, id C.jlong, index C.jint) C.jbyteArray {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var raw []byte
	if value, ok := notificationTimelines.Load(int64(id)); ok {
		raw = []byte(value.(notificationTimeline).lineText(int(index)))
	}
	return C.overlayBytes(env, (*C.jbyte)(unsafe.Pointer(unsafe.SliceData(raw))), C.jint(len(raw)))
}

//export Java_com_muses_player_core_media_playback_OverlayNative_sessionLrc
func Java_com_muses_player_core_media_playback_OverlayNative_sessionLrc(env *C.JNIEnv, receiver C.jobject, id C.jlong) C.jbyteArray {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	value, ok := notificationTimelines.Load(int64(id))
	if !ok {
		return C.overlayBytes(env, nil, 0)
	}
	raw := value.(notificationTimeline).sessionLRC()
	return C.overlayBytes(env, (*C.jbyte)(unsafe.Pointer(unsafe.SliceData(raw))), C.jint(len(raw)))
}

var androidRecovery mediaRecovery

//export Java_com_muses_player_core_media_playback_PlaybackNative_reset
func Java_com_muses_player_core_media_playback_PlaybackNative_reset(env *C.JNIEnv, receiver C.jobject) {
	androidRecovery.reset()
}

//export Java_com_muses_player_core_media_playback_PlaybackNative_recoverQueue
func Java_com_muses_player_core_media_playback_PlaybackNative_recoverQueue(env *C.JNIEnv, receiver C.jobject, payload C.jbyteArray) C.jbyteArray {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	n := C.overlaySize(env, payload)
	var data []byte
	if n > 0 && n <= 32<<20 {
		data = make([]byte, n)
		C.overlayRead(env, payload, (*C.jbyte)(unsafe.Pointer(&data[0])), n)
	}
	out := androidRecovery.reply(data)
	return C.overlayBytes(env, (*C.jbyte)(unsafe.Pointer(&out[0])), C.jint(len(out)))
}

var focusSupported = sync.OnceValue(func() bool {
	var manufacturer, version [C.PROP_VALUE_MAX]C.char
	C.focusProperty(0, &manufacturer[0])
	C.focusProperty(1, &version[0])
	return supportsFocusNotification(C.GoString(&manufacturer[0]), C.GoString(&version[0]))
})

//export Java_com_muses_player_core_media_playback_PlaybackNative_focusSupported
func Java_com_muses_player_core_media_playback_PlaybackNative_focusSupported(env *C.JNIEnv, receiver C.jobject) C.jboolean {
	if focusSupported() {
		return 1
	}
	return 0
}

//export Java_com_muses_player_core_media_playback_PlaybackNative_focusNotification
func Java_com_muses_player_core_media_playback_PlaybackNative_focusNotification(env *C.JNIEnv, receiver C.jobject, title, artist C.jbyteArray, cover C.jboolean) C.jbyteArray {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	out := focusNotification(jniUTF8(env, title), jniUTF8(env, artist), cover != 0)
	return C.overlayBytes(env, (*C.jbyte)(unsafe.Pointer(unsafe.SliceData(out))), C.jint(len(out)))
}

//export Java_com_muses_player_core_media_playback_PlaybackNative_notificationFavorite
func Java_com_muses_player_core_media_playback_PlaybackNative_notificationFavorite(env *C.JNIEnv, receiver C.jobject, path, data C.jbyteArray) C.jbyteArray {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	out := notificationFavorite(jniUTF8(env, path), []byte(jniUTF8(env, data)))
	return C.overlayBytes(env, (*C.jbyte)(unsafe.Pointer(unsafe.SliceData(out))), C.jint(len(out)))
}

//export Java_com_muses_player_core_media_playback_PlaybackNative_restoreConfig
func Java_com_muses_player_core_media_playback_PlaybackNative_restoreConfig(env *C.JNIEnv, receiver C.jobject, initialOne, initialShuffle, currentOne, currentShuffle C.jboolean) C.jint {
	return C.jint(mediaplan.RestorePlaybackConfig(initialOne != 0, initialShuffle != 0, currentOne != 0, currentShuffle != 0))
}

//export Java_com_muses_player_core_media_playback_PlaybackNative_lyricPoll
func Java_com_muses_player_core_media_playback_PlaybackNative_lyricPoll(env *C.JNIEnv, receiver C.jobject, now, read, cover C.jlong, changed, precise, accent C.jboolean) C.jint {
	return C.jint(mediaplan.LyricPoll(int64(now), int64(read), int64(cover), changed != 0, precise != 0, accent != 0))
}

//export Java_com_muses_player_core_media_playback_PlaybackNative_overlayPosition
func Java_com_muses_player_core_media_playback_PlaybackNative_overlayPosition(env *C.JNIEnv, receiver C.jobject, x, y, w, h, sw, sh C.jint) C.jlong {
	return C.jlong(mediaplan.OverlayPosition(int(x), int(y), int(w), int(h), int(sw), int(sh)))
}

//export Java_com_muses_player_core_media_playback_PlaybackNative_notificationPoll
func Java_com_muses_player_core_media_playback_PlaybackNative_notificationPoll(env *C.JNIEnv, receiver C.jobject, now, last C.jlong, changed, song, installed, requested, sameSong, hasLines, applied C.jboolean, songID C.jbyteArray) C.jint {
	state := mediaplan.NotificationState{
		Changed: changed != 0, HasSong: song != 0, Installed: installed != 0, Requested: requested != 0,
		SameSong: sameSong != 0, HasLines: hasLines != 0, Applied: applied != 0,
	}
	return C.jint(mediaplan.NotificationSessionPoll(int64(now), int64(last), state, func() string {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		return jniUTF8(env, songID)
	}))
}

//export Java_com_muses_player_core_media_playback_PlaybackNative_desktopSource
func Java_com_muses_player_core_media_playback_PlaybackNative_desktopSource(env *C.JNIEnv, receiver C.jobject, online, document, precise, loading C.jboolean) C.jint {
	return C.jint(mediaplan.DesktopSource(online != 0, document != 0, precise != 0, loading != 0))
}

//export Java_com_muses_player_core_media_playback_PlaybackNative_reassertLine
func Java_com_muses_player_core_media_playback_PlaybackNative_reassertLine(env *C.JNIEnv, receiver C.jobject, now, last C.jlong, changed, overwritten C.jboolean) C.jboolean {
	if mediaplan.ReassertLine(int64(now), int64(last), changed != 0, overwritten != 0) {
		return 1
	}
	return 0
}

var gestures sync.Map

//export Java_com_muses_player_core_media_playback_OverlayNative_gesture
func Java_com_muses_player_core_media_playback_OverlayNative_gesture(env *C.JNIEnv, receiver C.jobject) C.jlong {
	id := overlayID.Add(1)
	gestures.Store(id, &mediaplan.OverlayGesture{})
	return C.jlong(id)
}

//export Java_com_muses_player_core_media_playback_OverlayNative_touch
func Java_com_muses_player_core_media_playback_OverlayNative_touch(env *C.JNIEnv, receiver C.jobject, id C.jlong, action C.jint, x, y C.jfloat, slop, left, top, w, h, sw, sh C.jint) C.jlong {
	// 所有事件都由同一个 Android 窗口线程投递。
	if g, ok := gestures.Load(int64(id)); ok {
		return C.jlong(g.(*mediaplan.OverlayGesture).Touch(int(action), float32(x), float32(y), int(slop), int(left), int(top), int(w), int(h), int(sw), int(sh)))
	}
	return 0
}

//export Java_com_muses_player_core_media_playback_OverlayNative_sample
func Java_com_muses_player_core_media_playback_OverlayNative_sample(env *C.JNIEnv, receiver C.jobject, w, h C.jint) C.jint {
	return C.jint(mediaplan.ThumbnailSample(int(w), int(h)))
}

//export Java_com_muses_player_core_media_playback_PlaybackNative_focusSize
func Java_com_muses_player_core_media_playback_PlaybackNative_focusSize(env *C.JNIEnv, receiver C.jobject, width, height C.jint) C.jlong {
	w, h := mediaplan.FocusSize(int(width), int(height))
	return C.jlong(int64(w)<<32 | int64(h))
}

//export Java_com_muses_player_core_media_playback_PlaybackNative_cacheCover
func Java_com_muses_player_core_media_playback_PlaybackNative_cacheCover(env *C.JNIEnv, receiver C.jobject, key, data C.jbyteArray, scan C.jboolean) C.jbyteArray {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	base := appDataDirectory()
	var out []byte
	if base != "" {
		uri, err := mediaplan.WriteCover(filepath.Join(filepath.Dir(base), "cache"), jniUTF8(env, key), jniUTF8(env, data), scan != 0)
		if err == nil {
			out = []byte(uri)
		}
	}
	return C.overlayBytes(env, (*C.jbyte)(unsafe.Pointer(unsafe.SliceData(out))), C.jint(len(out)))
}
