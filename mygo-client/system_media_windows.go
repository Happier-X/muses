package main

import (
	"context"
	"fmt"
	"log"
	"runtime"
	"sync/atomic"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

var (
	combase             = windows.NewLazySystemDLL("combase.dll")
	roInitialize        = combase.NewProc("RoInitialize")
	roUninitialize      = combase.NewProc("RoUninitialize")
	roActivationFactory = combase.NewProc("RoGetActivationFactory")
	windowsCreateString = combase.NewProc("WindowsCreateString")
	windowsDeleteString = combase.NewProc("WindowsDeleteString")
	mediaDispatch       atomic.Pointer[func(string)]
)

type winMediaObject struct {
	vtable *[34]uintptr
}

//go:uintptrescapes
func (object *winMediaObject) call(slot int, args ...uintptr) uintptr {
	result, _, _ := syscall.SyscallN(object.vtable[slot], append([]uintptr{uintptr(unsafe.Pointer(object))}, args...)...)
	return result
}

//go:uintptrescapes
func (object *winMediaObject) get(slot int, args ...uintptr) *winMediaObject {
	var result *winMediaObject
	if int32(object.call(slot, append(args, uintptr(unsafe.Pointer(&result)))...)) < 0 {
		return nil
	}
	return result
}

func (object *winMediaObject) release() {
	if object != nil {
		object.call(2)
	}
}

func mediaGUID(value string) windows.GUID {
	guid, err := windows.GUIDFromString(value)
	if err != nil {
		panic(err)
	}
	return guid
}

var (
	iidMediaInterop = mediaGUID("{DDB0472D-C911-4A1F-86D9-DC3D71A95F5A}")
	iidMedia        = mediaGUID("{99FA3FF4-1742-42A6-902E-087D41F965EC}")
	iidMedia2       = mediaGUID("{EA98D2F6-7F3C-4AF2-A586-72889808EFB1}")
	iidMusic2       = mediaGUID("{00368462-97D3-44B9-B00F-008AFCEFAF18}")
	iidActivation   = mediaGUID("{00000035-0000-0000-C000-000000000046}")
	iidUnknown      = mediaGUID("{00000000-0000-0000-C000-000000000046}")
	iidAgile        = mediaGUID("{94EA2B94-E9CC-49E0-C0FF-EE64CA8F5B90}")
	iidMediaHandler = mediaGUID("{0557E996-7B23-5BAE-AA81-EA0D671143A4}")
)

// 按钮委托由进程持有，系统可在媒体会话线程之外回调。
var mediaButtonHandler = struct{ vtable *[4]uintptr }{&[4]uintptr{
	windows.NewCallback(func(self unsafe.Pointer, iid *windows.GUID, out *unsafe.Pointer) uintptr {
		switch *iid {
		case iidUnknown, iidAgile, iidMediaHandler:
			*out = self
			return 0
		default:
			*out = nil
			return 0x80004002
		}
	}),
	windows.NewCallback(func(uintptr) uintptr { return 2 }),
	windows.NewCallback(func(uintptr) uintptr { return 1 }),
	windows.NewCallback(func(_ uintptr, _ uintptr, event *winMediaObject) uintptr {
		var button int32
		if int32(event.call(6, uintptr(unsafe.Pointer(&button)))) < 0 {
			return 0
		}
		action := map[int32]string{0: "resume", 1: "pause", 6: "next", 7: "previous"}[button]
		if dispatch := mediaDispatch.Load(); action != "" && dispatch != nil {
			go mygo.RunOnMain(func() { (*dispatch)(action) })
		}
		return 0
	}),
}}

func mediaString(value string) uintptr {
	if value == "" {
		return 0
	}
	chars, err := windows.UTF16FromString(value)
	if err != nil {
		return 0
	}
	var result uintptr
	windowsCreateString.Call(uintptr(unsafe.Pointer(&chars[0])), uintptr(len(chars)-1), uintptr(unsafe.Pointer(&result)))
	runtime.KeepAlive(chars)
	return result
}

func mediaFactory(name string, iid *windows.GUID) *winMediaObject {
	hstring := mediaString(name)
	defer windowsDeleteString.Call(hstring)
	var result *winMediaObject
	if hr, _, _ := roActivationFactory.Call(hstring, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&result))); int32(hr) < 0 {
		return nil
	}
	return result
}

func runSystemMediaControls(ctx context.Context, hwnd uintptr, updates <-chan state, dispatch func(string)) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := roInitialize.Call(1); int32(hr) < 0 {
		log.Printf("初始化 Windows 系统媒体控件失败：0x%x", uint32(hr))
		return
	}
	defer roUninitialize.Call()
	if err := serveSystemMediaControls(ctx, hwnd, updates, dispatch); err != nil {
		log.Printf("Windows 系统媒体控件：%v", err)
	}
}

func serveSystemMediaControls(ctx context.Context, hwnd uintptr, updates <-chan state, dispatch func(string)) error {
	factory := mediaFactory("Windows.Media.SystemMediaTransportControls", &iidMediaInterop)
	if factory == nil {
		return fmt.Errorf("无法取得媒体控件工厂")
	}
	controls := factory.get(6, hwnd, uintptr(unsafe.Pointer(&iidMedia)))
	factory.release()
	if controls == nil {
		return fmt.Errorf("无法为主窗口注册媒体会话")
	}
	defer controls.release()
	mediaDispatch.Store(&dispatch)
	defer mediaDispatch.Store(nil)
	var token uintptr
	if hr := controls.call(32, uintptr(unsafe.Pointer(&mediaButtonHandler)), uintptr(unsafe.Pointer(&token))); int32(hr) < 0 {
		return fmt.Errorf("无法订阅系统媒体按钮：0x%x", uint32(hr))
	}
	defer controls.call(33, token)
	defer controls.call(11, 0)

	updater := controls.get(8)
	defer updater.release()
	var music, music2 *winMediaObject
	if updater != nil {
		updater.call(7, 1) // 音乐
		music = updater.get(12)
		if music != nil {
			defer music.release()
			music2 = music.get(0, uintptr(unsafe.Pointer(&iidMusic2)))
			defer music2.release()
		}
	}
	controls2 := controls.get(0, uintptr(unsafe.Pointer(&iidMedia2)))
	defer controls2.release()
	var timeline *winMediaObject
	if controls2 != nil {
		factory := mediaFactory("Windows.Media.SystemMediaTransportControlsTimelineProperties", &iidActivation)
		if factory != nil {
			timeline = factory.get(6)
			factory.release()
			defer timeline.release()
		}
	}

	var previous state
	var previousStatus uintptr
	for {
		select {
		case <-ctx.Done():
			return nil
		case current := <-updates:
			if current.SongID != previous.SongID {
				var enabled uintptr
				if current.SongID != "" {
					enabled = 1
				}
				for _, slot := range []int{11, 13, 17, 25, 27} {
					controls.call(slot, enabled)
				}
			}
			if status := systemMediaPlaybackStatus(current); status != previousStatus {
				controls.call(7, status)
				previousStatus = status
			}
			if current.Song != nil && music != nil && (previous.Song == nil || *current.Song != *previous.Song) {
				setMediaText(music, 7, current.Song.Title)
				setMediaText(music, 11, current.Song.Artist)
				if music2 != nil {
					setMediaText(music2, 7, current.Song.Album)
				}
				updater.call(17)
			}
			if timeline != nil && current.DurationMs > 0 &&
				(current.PositionMs != previous.PositionMs || current.DurationMs != previous.DurationMs || current.SongID != previous.SongID) {
				duration := uintptr(current.DurationMs * 10_000)
				timeline.call(9, duration)
				timeline.call(11, 0)
				timeline.call(13, duration)
				timeline.call(15, uintptr(min(max(current.PositionMs, 0), current.DurationMs)*10_000))
				controls2.call(12, uintptr(unsafe.Pointer(timeline)))
			}
			previous = current
		}
	}
}

func systemMediaPlaybackStatus(current state) uintptr {
	switch {
	case current.Song == nil:
		return 2 // 已停止
	case current.IsPlaying:
		return 3 // 正在播放
	default:
		return 4 // 已暂停
	}
}

func setMediaText(object *winMediaObject, slot int, text string) {
	hstring := mediaString(text)
	defer windowsDeleteString.Call(hstring)
	object.call(slot, hstring)
}
