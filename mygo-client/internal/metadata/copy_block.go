package metadata

import (
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"muses/mygo-client/internal/contract"
)

// 文件只打开一次。每次交回进度时暂存会话，宿主断开后自动释放未提交的文件。
type localCopy struct {
	id, name, temp string
	root           *os.Root
	src, dst       *os.File
	origin, staged os.FileInfo
	offset         int64
	ready          bool
}

type copyLease struct {
	copy  *localCopy
	timer *time.Timer
}

var localCopies sync.Map

func (c *localCopy) park(timeout time.Duration) {
	lease := &copyLease{copy: c}
	lease.timer = time.AfterFunc(timeout, func() {
		if localCopies.CompareAndDelete(c.id, lease) {
			c.discard()
		}
	})
	localCopies.Store(c.id, lease)
}

func takeCopy(id string) *localCopy {
	v, ok := localCopies.LoadAndDelete(id)
	if !ok {
		return nil
	}
	lease := v.(*copyLease)
	lease.timer.Stop()
	return lease.copy
}

func (c *localCopy) discard() {
	if c.src != nil {
		c.src.Close()
	}
	if c.dst != nil {
		c.dst.Close()
	}
	if c.root != nil {
		if info, err := c.root.Lstat(c.temp); err == nil && c.staged != nil && os.SameFile(c.staged, info) {
			c.root.Remove(c.temp)
		}
		c.root.Close()
	}
}

var errCopyFailed = errors.New("无法写入临时文件，原文件未改动")
var errCopyExists = errors.New("目标文件已存在，未覆盖")

func (c *localCopy) start(source, folder string, length int64) error {
	if !filepath.IsAbs(folder) {
		return errors.New("保存目录无效")
	}
	c.name = filepath.Base(source)
	if !filepath.IsAbs(source) || !filepath.IsLocal(c.name) || c.name == "." || length < 0 {
		return errors.New("文件名无效")
	}
	var err error
	c.src, err = os.Open(source)
	if err != nil {
		return errCopyFailed
	}
	c.origin, err = c.src.Stat()
	if err != nil || !c.origin.Mode().IsRegular() || c.origin.Size() != length {
		return errCopyFailed
	}
	if os.MkdirAll(folder, 0755) != nil {
		return errors.New("保存目录不可用")
	}
	dir, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return errors.New("保存目录不可用")
	}
	c.root, err = os.OpenRoot(dir)
	if err != nil {
		return errors.New("保存目录不可用")
	}
	if _, err = c.root.Lstat(c.name); err == nil {
		return errCopyExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return errCopyFailed
	}
	c.id = rand.Text()
	c.temp = ".muses-" + rand.Text() + ".part"
	c.dst, err = c.root.OpenFile(c.temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errCopyFailed
	}
	c.staged, err = c.dst.Stat()
	if err != nil {
		return errCopyFailed
	}
	return nil
}

// 每隔约 150 毫秒交还控制权，让宿主报告进度、响应取消。写满后仍须确认才发布。
func (c *localCopy) advance(deadline time.Time) error {
	for c.offset < c.origin.Size() {
		count := min(int64(512<<10), c.origin.Size()-c.offset)
		n, err := io.CopyN(c.dst, c.src, count)
		if err != nil || n != count {
			return errCopyFailed
		}
		c.offset += n
		if time.Now().After(deadline) && c.offset < c.origin.Size() {
			return nil
		}
	}
	if c.dst.Sync() != nil {
		return errCopyFailed
	}
	err := c.dst.Close()
	c.dst = nil
	if err != nil {
		return errCopyFailed
	}
	c.ready = true
	return nil
}

func (c *localCopy) commit() error {
	if !c.ready {
		return errCopyFailed
	}
	src, err := c.src.Stat()
	if err != nil || src.Size() != c.origin.Size() || !src.ModTime().Equal(c.origin.ModTime()) {
		return errCopyFailed
	}
	actual, err := c.root.Lstat(c.temp)
	if err != nil || !os.SameFile(actual, c.staged) || actual.Size() != src.Size() {
		return errCopyFailed
	}
	if err = publishCopy(c.root, c.temp, c.name); errors.Is(err, os.ErrExist) {
		return errCopyExists
	} else if err != nil {
		return errCopyFailed
	}
	return nil
}

func localCopyCommand(m object) contract.LocalCopyState {
	var c *localCopy
	var err error
	var result contract.LocalCopyState
	if m["cmd"] == "startLocalCopy" {
		c = &localCopy{}
		err = c.start(val(m, "source"), val(m, "folder"), longValue(m["length"]))
	} else {
		c = takeCopy(val(m, "session"))
		if c == nil {
			return contract.LocalCopyState{Error: new("保存会话已结束，请重试")}
		}
		if m["cmd"] == "finishLocalCopy" {
			defer c.discard()
			if m["commit"] == true {
				if e := c.commit(); e != nil {
					result.Error = new(e.Error())
				} else {
					result.Location = new(filepath.Join(c.root.Name(), c.name))
				}
			}
			return result
		}
		if c.ready || longValue(m["offset"]) != c.offset {
			err = errCopyFailed
		}
	}
	if err == nil {
		err = c.advance(time.Now().Add(150 * time.Millisecond))
	}
	if err != nil {
		c.discard()
		return contract.LocalCopyState{Error: new(err.Error())}
	}
	result.Session, result.Offset, result.Done = c.id, c.offset, c.ready
	c.park(2 * time.Minute)
	return result
}
