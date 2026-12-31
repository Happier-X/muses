package main

/*
#include <jni.h>
static jint payloadSize(JNIEnv *env,jbyteArray data){
 return (*env)->GetArrayLength(env,data);
}
static void readPayload(JNIEnv *env,jbyteArray data,jbyte *dst,jint size){
 (*env)->GetByteArrayRegion(env,data,0,size,dst);
}
static jbyteArray writePayload(JNIEnv *env,jbyte *src,jint size){
 jbyteArray result=(*env)->NewByteArray(env,size);
 if(result && size) (*env)->SetByteArrayRegion(env,result,0,size,src);
 return result;
}
*/
import "C"
import (
	"context"
	"encoding/json"
	"muses/mygo-client/internal/transfer"
	"path/filepath"
	"runtime"

	"unsafe"
)

//export Java_dev_mygo_MusesCatalog_historyRevision
func Java_dev_mygo_MusesCatalog_historyRevision(env *C.JNIEnv, receiver C.jobject) C.jlong {
	return C.jlong(historyRevision.Load())
}

//export Java_dev_mygo_MusesCatalog_initialize
func Java_dev_mygo_MusesCatalog_initialize(env *C.JNIEnv, receiver C.jobject, payload C.jbyteArray) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	size := C.payloadSize(env, payload)
	if size <= 0 || size > 4096 {
		return
	}
	data := make([]byte, size)
	C.readPayload(env, payload, (*C.jbyte)(unsafe.Pointer(&data[0])), size)
	var dirs struct{ Files, Database string }
	if json.Unmarshal(data, &dirs) == nil && filepath.IsAbs(dirs.Files) && filepath.IsAbs(dirs.Database) {
		androidDatabase.CompareAndSwap(nil, &dirs.Database)
		androidFiles.CompareAndSwap(nil, &dirs.Files)
	}
}

//export Java_dev_mygo_MusesCatalog_request
func Java_dev_mygo_MusesCatalog_request(env *C.JNIEnv, receiver C.jobject, payload C.jbyteArray) C.jbyteArray {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	size := C.payloadSize(env, payload)
	result := []byte("[]")
	if size > 0 && size <= 16<<20 {
		data := make([]byte, size)
		C.readPayload(env, payload, (*C.jbyte)(unsafe.Pointer(&data[0])), size)
		result = catalogDispatch(context.Background(), data, queryCatalog)
	}
	if len(result) == 0 {
		return C.writePayload(env, nil, 0)
	}
	return C.writePayload(env, (*C.jbyte)(unsafe.Pointer(&result[0])), C.jint(len(result)))
}

var audioTransfers = transfer.Manager{Inspect: inspectMobileDownload}

// 安卓进程内调用由平台传入应用私有暂存目录。
func transferDirectory() string { return filepath.Join(appDataDirectory(), "pending-downloads") }
