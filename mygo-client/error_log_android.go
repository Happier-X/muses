package main

/*
#include <jni.h>
static jint logSize(JNIEnv *env,jbyteArray src){return (*env)->GetArrayLength(env,src);}
static void logRead(JNIEnv *env,jbyteArray src,jbyte* dst,jint size){(*env)->GetByteArrayRegion(env,src,0,size,dst);}
*/
import "C"
import (
	"context"
	"log"
	"runtime"
	"time"
	"unsafe"
)

var mobileLogs errorLog
var crashDirectory string

func logString(env *C.JNIEnv, src C.jbyteArray) string {
	n := C.logSize(env, src)
	if n <= 0 {
		return ""
	}
	b := make([]byte, int(n))
	C.logRead(env, src, (*C.jbyte)(unsafe.Pointer(&b[0])), n)
	return string(b)
}

//export Java_com_muses_player_core_data_log_NativeErrorLog_restore
func Java_com_muses_player_core_data_log_NativeErrorLog_restore(env *C.JNIEnv, receiver C.jobject, directory C.jbyteArray) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	crashDirectory = logString(env, directory)
	if err := mobileLogs.restore(crashDirectory); err != nil {
		log.Print(err)
	}
}

//export Java_com_muses_player_core_data_log_NativeErrorLog_record
func Java_com_muses_player_core_data_log_NativeErrorLog_record(env *C.JNIEnv, receiver C.jobject, isError C.jboolean, tag, message C.jbyteArray) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	level := "WARN"
	if isError != 0 {
		level = "ERROR"
	}
	mobileLogs.add(logEntry{time.Now(), level, logString(env, tag), logString(env, message), false})
}

//export Java_com_muses_player_core_data_log_NativeErrorLog_crash
func Java_com_muses_player_core_data_log_NativeErrorLog_crash(env *C.JNIEnv, receiver C.jobject, message C.jbyteArray) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := mobileLogs.crash(crashDirectory, logString(env, message)); err != nil {
		log.Print(err)
	}
}

func readErrorLog(ctx context.Context) (string, error) {
	cfg, err := platformUpdateConfig(ctx)
	if err != nil {
		return "", err
	}
	return mobileLogs.dump(cfg.Version, time.Now()), nil
}
