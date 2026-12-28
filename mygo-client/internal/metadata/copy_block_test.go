package metadata

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"muses/mygo-client/internal/contract"
)

func copyFixture(t *testing.T) (string, string, []byte) {
	t.Helper()
	dir := t.TempDir()
	source := filepath.Join(dir, "测试歌曲.flac")
	data := bytes.Repeat([]byte{4, 6, 9}, 1500000)
	if err := os.WriteFile(source, data, 0600); err != nil {
		t.Fatal(err)
	}
	return source, filepath.Join(dir, "保存位置"), data
}

func startTestCopy(t *testing.T, source, folder string, size int) contract.LocalCopyState {
	t.Helper()
	s := localCopyCommand(object{"cmd": "startLocalCopy", "source": source, "folder": folder, "length": json.Number(fmt.Sprint(size))})
	if s.Error != nil {
		t.Fatal(*s.Error)
	}
	t.Cleanup(func() {
		if c := takeCopy(s.Session); c != nil {
			c.discard()
		}
	})
	for !s.Done {
		s = localCopyCommand(object{"cmd": "continueLocalCopy", "session": s.Session, "offset": json.Number(fmt.Sprint(s.Offset))})
		if s.Error != nil {
			t.Fatal(*s.Error)
		}
	}
	if s.Offset != int64(size) {
		t.Fatal(s)
	}
	return s
}

func TestLocalCopyCommit(t *testing.T) {
	source, folder, data := copyFixture(t)
	target := filepath.Join(folder, filepath.Base(source))
	s := startTestCopy(t, source, folder, len(data))
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("确认前出现成品", err)
	}
	finish := object{"cmd": "finishLocalCopy", "session": s.Session, "commit": true}
	result := localCopyCommand(finish)
	if result.Error != nil {
		t.Fatal(*result.Error)
	}
	// 提交返回已解析的保存目录，调用方传入的目录可能是短名或链接。
	resolved, err := filepath.EvalSymlinks(folder)
	if err != nil {
		t.Fatal(err)
	}
	if result.Location == nil {
		t.Fatal("提交后未返回保存位置")
	}
	if want := filepath.Join(resolved, filepath.Base(source)); *result.Location != want {
		t.Fatalf("保存位置为 %q，期望 %q", *result.Location, want)
	}
	if localCopyCommand(finish).Error == nil {
		t.Fatal("重复提交")
	}
	for _, name := range []string{source, target} {
		got, err := os.ReadFile(name)
		if err != nil || !bytes.Equal(got, data) {
			t.Fatal(name, err)
		}
	}
	if files, err := os.ReadDir(folder); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}

// 强制第一段提前返回，不依赖测试机器的磁盘速度。
func partialCopy(t *testing.T, timeout time.Duration) (*localCopy, string, string, []byte) {
	t.Helper()
	source, folder, data := copyFixture(t)
	c := new(localCopy)
	if err := c.start(source, folder, int64(len(data))); err != nil {
		t.Fatal(err)
	}
	if err := c.advance(time.Time{}); err != nil || c.ready || c.offset == 0 {
		c.discard()
		t.Fatal(err, c.offset)
	}
	c.park(timeout)
	t.Cleanup(func() {
		if left := takeCopy(c.id); left != nil {
			left.discard()
			t.Error("保存会话未释放")
		}
		if _, err := os.Stat(filepath.Join(folder, c.temp)); !os.IsNotExist(err) {
			t.Error("残留临时文件", err)
		}
	})
	return c, source, filepath.Join(folder, c.name), data
}

func TestLocalCopyAbort(t *testing.T) {
	for _, action := range []string{"取消", "提前提交", "重复进度", "会话过期"} {
		t.Run(action, func(t *testing.T) {
			timeout := time.Minute
			if action == "会话过期" {
				timeout = 20 * time.Millisecond
			}
			c, _, target, _ := partialCopy(t, timeout)
			switch action {
			case "会话过期":
				deadline := time.Now().Add(2 * time.Second)
				for time.Now().Before(deadline) {
					if _, err := os.Stat(filepath.Join(filepath.Dir(target), c.temp)); os.IsNotExist(err) {
						break
					}
					time.Sleep(5 * time.Millisecond)
				}
			case "重复进度":
				if localCopyCommand(object{"cmd": "continueLocalCopy", "session": c.id, "offset": json.Number("0")}).Error == nil {
					t.Fatal("接受了过期进度")
				}
			default:
				result := localCopyCommand(object{"cmd": "finishLocalCopy", "session": c.id, "commit": action == "提前提交"})
				if (result.Error == nil) != (action == "取消") {
					t.Fatal(result)
				}
			}
			if _, err := os.Stat(target); !os.IsNotExist(err) {
				t.Fatal("残留成品", err)
			}
		})
	}
}

func TestLocalCopyContinue(t *testing.T) {
	for _, action := range []string{"目标抢占", "源文件变化", "继续复制"} {
		t.Run(action, func(t *testing.T) {
			c, source, target, data := partialCopy(t, time.Minute)
			state := contract.LocalCopyState{Offset: c.offset}
			for !state.Done {
				prev := state.Offset
				state = localCopyCommand(object{"cmd": "continueLocalCopy", "session": c.id, "offset": json.Number(fmt.Sprint(prev))})
				if state.Error != nil || state.Offset <= prev {
					t.Fatal(state)
				}
			}
			switch action {
			case "目标抢占":
				if err := os.WriteFile(target, []byte("已有文件"), 0600); err != nil {
					t.Fatal(err)
				}
			case "源文件变化":
				if err := os.Truncate(source, 2); err != nil {
					t.Fatal(err)
				}
			}
			result := localCopyCommand(object{"cmd": "finishLocalCopy", "session": c.id, "commit": true})
			if (result.Error == nil) != (action == "继续复制") {
				t.Fatal(result)
			}
			got, err := os.ReadFile(target)
			switch action {
			case "目标抢占":
				if string(got) != "已有文件" {
					t.Fatal("同名文件被改写")
				}
			case "继续复制":
				if !bytes.Equal(got, data) {
					t.Fatal("续写内容不完整")
				}
			default:
				if !os.IsNotExist(err) {
					t.Fatal("残留成品", err)
				}
			}
		})
	}
}
