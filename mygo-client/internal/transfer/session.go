package transfer

import (
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

type command struct {
	Action, ID, Task, URL, Validator, Directory string
	Upload                                      *uploadOptions
	Higher                                      bool
}
type snapshot struct {
	Next string
	uploadState
	Ready, Done, Unavailable    bool
	Bytes                       int64
	Total                       *int64
	Validator, Error, Extension string
}
type job struct {
	answer chan bool
	mu     sync.Mutex
	state  snapshot
	done   chan struct{}
	cancel context.CancelFunc
	expiry *time.Timer
	task   string
}

func (j *job) progress(n int64, total *int64, tag string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.state.Ready = true
	j.state.Bytes = n
	j.state.Total = total
	j.state.Validator = tag
}

type Manager struct {
	mu   sync.Mutex
	jobs map[string]*job
}

var identifier = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")

func (m *Manager) remove(id string, j *job) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.jobs[id] == j {
		delete(m.jobs, id)
		j.expiry.Stop()
		j.cancel()
	}
}

func (m *Manager) open(r command, base string) *job {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.jobs == nil {
		m.jobs = make(map[string]*job)
	}
	if r.Action != "start" {
		j := m.jobs[r.ID]
		if j != nil {
			j.expiry.Reset(time.Minute)
		}
		return j
	}
	if !identifier.MatchString(r.Task) || m.jobs[r.ID] != nil || !filepath.IsAbs(base) || filepath.Clean(r.Directory) != filepath.Clean(base) {
		return nil
	}
	for _, active := range m.jobs {
		if active.task == r.Task {
			return nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	j := &job{answer: make(chan bool, 1), task: r.Task, done: make(chan struct{}), cancel: cancel}
	m.jobs[r.ID] = j
	// 平台进程丢失后，终止无人接收的下载并回收状态。
	j.expiry = time.AfterFunc(time.Minute, func() { j.cancel(); <-j.done; m.remove(r.ID, j) })
	go func() {
		defer close(j.done)
		defer cancel()
		var err error
		if r.Upload != nil {
			err = j.upload(ctx, base, r)
		} else {
			err = j.download(ctx, base, r)
		}
		j.mu.Lock()
		defer j.mu.Unlock()
		j.state.Done = true
		if err != nil {
			j.state.Error = err.Error()
		}
	}()
	return j
}

func (m *Manager) Dispatch(data []byte, base string) []byte {
	var r command
	if json.Unmarshal(data, &r) != nil || !identifier.MatchString(r.ID) {
		return failure()
	}
	j := m.open(r, base)
	if j == nil {
		return failure()
	}
	if r.Action == "quality" {
		j.mu.Lock()
		if j.state.Probe != "" && j.state.Probe == r.Validator {
			j.state.Probe = ""
			j.answer <- r.Higher
		}
		j.mu.Unlock()
	}
	if r.Action == "cancel" {
		j.cancel()
		<-j.done
	} else {
		select {
		case <-j.done:
		case <-time.After(200 * time.Millisecond):
		}
	}
	j.mu.Lock()
	state := j.state
	if !state.Done {
		state.Next = "poll"
		if state.Probe != "" {
			state.Next = "quality"
		}
	}
	j.mu.Unlock()
	if state.Done {
		<-j.done
		m.remove(r.ID, j)
	}
	result, _ := json.Marshal(state)
	return result
}

func failure() []byte {
	data, _ := json.Marshal(snapshot{Done: true, Error: "下载会话无效或已过期，请重试"})
	return data
}
