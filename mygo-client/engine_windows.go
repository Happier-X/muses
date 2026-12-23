package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	engineMu  sync.Mutex
	engineJob windows.Handle
)

var ensureEngineFn = ensureEngine

func engineReady(ctx context.Context) bool {
	e, err := readEndpoint()
	if err != nil {
		return false
	}
	probe, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	var health struct {
		OK  bool
		App string
	}
	return e.request(probe, local, "/health", nil, &health) == nil && health.OK && health.App == "muses-engine"
}

func ensureEngine(ctx context.Context) error {
	engineMu.Lock()
	defer engineMu.Unlock()
	if engineReady(ctx) {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if engineJob != 0 {
		windows.CloseHandle(engineJob)
		engineJob = 0
	}
	app, err := os.Executable()
	if err != nil {
		return err
	}
	path := filepath.Join(filepath.Dir(app), "engine", "MusesEngine", "MusesEngine.exe")
	job, err := startEngine(path)
	if err != nil {
		return fmt.Errorf("无法启动 Muses 引擎：%w", err)
	}
	startup, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		if engineReady(startup) {
			engineJob = job
			return nil
		}
		select {
		case <-startup.Done():
			windows.CloseHandle(job)
			return fmt.Errorf("Muses 引擎未就绪：%w", startup.Err())
		case <-tick.C:
		}
	}
}

func startEngine(path string) (windows.Handle, error) {
	executable, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	command, err := windows.UTF16PtrFromString(windows.EscapeArg(path))
	if err != nil {
		return 0, err
	}
	directory, err := windows.UTF16PtrFromString(filepath.Dir(path))
	if err != nil {
		return 0, err
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	started := false
	defer func() {
		if !started {
			windows.CloseHandle(job)
		}
	}()
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return 0, err
	}
	attributes, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return 0, err
	}
	defer attributes.Delete()
	// 创建进程时就加入作业对象，窗口退出时由系统回收引擎和音频进程。
	const jobListAttribute = 0x0002000d
	if err := attributes.Update(jobListAttribute, unsafe.Pointer(&job), unsafe.Sizeof(job)); err != nil {
		return 0, err
	}
	startup := windows.StartupInfoEx{ProcThreadAttributeList: attributes.List()}
	startup.Cb = uint32(unsafe.Sizeof(startup))
	var process windows.ProcessInformation
	if err := windows.CreateProcess(executable, command, nil, nil, false,
		windows.CREATE_NO_WINDOW|windows.EXTENDED_STARTUPINFO_PRESENT, nil, directory,
		&startup.StartupInfo, &process); err != nil {
		return 0, err
	}
	windows.CloseHandle(process.Thread)
	windows.CloseHandle(process.Process)
	started = true
	return job, nil
}
