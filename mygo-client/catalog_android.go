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
	"runtime"
	"unsafe"
)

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

// 安卓进程内调用由平台传入应用私有暂存目录。
func transferDirectory() string { return "" }
