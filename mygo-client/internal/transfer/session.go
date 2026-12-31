package transfer

import (
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"muses/mygo-client/internal/contract"
)

type command struct {
	Action, ID, Task, URL, Validator, Directory string
	Upload                                      *uploadOptions
	Covers                                      []string
	CheckAuthorization                          *string
	Incoming, Existing                          *contract.DownloadAudioQuality
}
type snapshot struct {
	Next     string
	Decision contract.TransferDecision
	Missing  bool `json:",omitempty"`
	uploadState
	Ready, Done, Unavailable    bool
	Bytes                       int64
	Total                       *int64
	Validator, Error, Extension string
}
type job struct {
	inspect         Inspector
	answer          chan bool
	mu              sync.Mutex
	state           snapshot
	done            chan struct{}
	cancel          context.CancelFunc
	expiry          *time.Timer
	task            string
	uploading       bool
	progressChanged bool
	lastMessage     string
}

func (j *job) progress(n int64, total *int64, tag string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.progressChanged = j.progressChanged || !j.state.Ready || j.state.Bytes != n || j.state.Validator != tag ||
		(j.state.Total == nil) != (total == nil) || total != nil && j.state.Total != nil && *total != *j.state.Total
	j.state.Ready = true
	j.state.Bytes = n
	j.state.Total = total
	j.state.Validator = tag
}

// 只提交发生变化的字段，续传标记与下载位置始终成对写入。
func (s snapshot) patch(upload, progress, notice bool) *contract.TransferPatch {
	if !progress && !(upload && notice) {
		return nil
	}
	if !upload {
		p := &contract.TransferPatch{Phase: "DOWNLOADING", DownloadedBytes: &s.Bytes, TotalBytes: s.Total, ClearTotalBytes: s.Total == nil}
		if s.Validator == "" {
			p.ClearResumeValidator = true
		} else {
			p.ResumeValidator = &s.Validator
		}
		return p
	}
	p := &contract.TransferPatch{Phase: "UPLOADING"}
	if progress {
		p.TransferredBytes = &s.Bytes
	}
	if notice {
		if s.Message == "" {
			p.ClearTransferMessage = true
		} else {
			p.TransferMessage = &s.Message
		}
	}
	return p
}

// 在同一把锁内取得传输状态和宿主需要执行的操作，避免第二次跨进程查询。
// 最后一帧再次提交进度，确保终态转换前保存续传信息。
func (j *job) report() snapshot {
	j.mu.Lock()
	defer j.mu.Unlock()
	state := j.state
	plan := &state.Decision
	plan.Patch = state.patch(j.uploading, j.progressChanged || state.Done && state.Ready, state.Message != j.lastMessage)
	j.progressChanged = false
	j.lastMessage = state.Message
	switch {
	case state.Unavailable:
		plan.Unavailable = true
	case state.Expired:
		plan.Expired = true
	case state.Error != "":
		plan.Error = &state.Error
	case state.Done:
		plan.Done = true
	case state.Probe != "":
		if !strings.HasPrefix(state.Probe, "quality-") || strings.ContainsAny(state.Probe, "/\\") {
			msg := "无效的音质探测文件"
			plan.Error = &msg
		} else {
			state.Next = "quality"
		}
	default:
		state.Next = "poll"
	}
	return state
}

type Inspector func(ctx context.Context, task, name string) (*contract.DownloadInspection, error)

type Manager struct {
	// 创建会话前设置。没有原生探测能力的平台仍交由宿主比较。
	Inspect Inspector
	mu      sync.Mutex
	jobs    map[string]*job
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
	j := &job{inspect: m.Inspect, uploading: r.Upload != nil, answer: make(chan bool, 1), task: r.Task, done: make(chan struct{}), cancel: cancel}
	m.jobs[r.ID] = j
	// 平台进程丢失后，终止无人接收的下载并回收状态。
	j.expiry = time.AfterFunc(time.Minute, func() { j.cancel(); <-j.done; m.remove(r.ID, j) })
	go func() {
		defer close(j.done)
		defer cancel()
		var err error
		if r.Covers != nil {
			name := stageCover(ctx, base, r)
			j.mu.Lock()
			j.state.Location = name
			j.mu.Unlock()
		} else if r.CheckAuthorization != nil {
			missing := savedFileMissing(ctx, r.URL, *r.CheckAuthorization)
			j.mu.Lock()
			j.state.Missing = missing
			j.mu.Unlock()
		} else if r.Upload != nil {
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
			j.answer <- r.Incoming != nil && r.Existing != nil && r.Incoming.HigherThan(*r.Existing)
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
	state := j.report()
	if state.Done {
		<-j.done
		m.remove(r.ID, j)
	}
	result, _ := json.Marshal(state)
	return result
}

func failure() []byte {
	msg := "下载会话无效或已过期，请重试"
	data, _ := json.Marshal(snapshot{Done: true, Error: msg, Decision: contract.TransferDecision{Error: &msg}})
	return data
}
