package metadata

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func audioDigest(in io.Reader, out io.Writer) (string, error) {
	h := sha256.New()
	if out == nil {
		out = h
	} else {
		out = io.MultiWriter(out, h)
	}
	if _, err := io.Copy(out, in); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func stageAudio(root *os.Root, src io.Reader, name string) (string, error) {
	file, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	hash, err := audioDigest(src, file)
	if err == nil {
		err = file.Sync()
	}
	if e := file.Close(); err == nil {
		err = e
	}
	if err != nil {
		root.Remove(name)
	}
	return hash, err
}
func pendingAudio(m object) any {
	fail := func(reason string) object { return object{"problem": reason} }
	const invalid = "本地音频完整性核验失败"
	if m["cmd"] == "digest" {
		f, e := os.Open(val(m, "file"))
		if e != nil {
			return fail(invalid)
		}
		defer f.Close()
		hash, e := audioDigest(f, nil)
		if e != nil {
			return fail(invalid)
		}
		return object{"hash": hash}
	}
	dir := val(m, "directory")
	if !filepath.IsAbs(dir) || os.MkdirAll(dir, 0700) != nil {
		return fail("无法创建本地待上传目录")
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return fail("无法打开本地待上传目录")
	}
	defer root.Close()
	tasks := []any{}
	raw, err := root.ReadFile("tasks.json")
	if err == nil {
		if !decode(raw, &tasks) {
			return fail("无法读取待补传任务")
		}
	} else if !os.IsNotExist(err) {
		return fail("无法读取待补传任务")
	}
	if m["cmd"] == "list" {
		return object{"tasks": tasks}
	}
	id := val(m, "id")
	var task object
	for _, v := range tasks {
		if get(v, "id") == id {
			task = obj(v)
		}
		if m["cmd"] == "prepare" && get(v, "songId") == get(m, "task", "songId") {
			return fail("这首歌曲已有待上传的刮削文件，请先补传")
		}
	}
	switch m["cmd"] {
	case "step":
		if task == nil || !davUUID.MatchString(id) {
			return fail("补传任务已失效")
		}
		phase := val(m, "phase")
		if phase == "head" {
			return object{"next": "get", "timeout": 90000}
		}
		if phase == "write" {
			return object{"next": "verify", "timeout": 90000}
		}
		name := "remote.part"
		if phase == "start" {
			name = val(task, "fileName")
		}
		if name == "" || filepath.Base(name) != name || !filepath.IsLocal(name) {
			return fail(invalid)
		}
		f, e := root.Open(filepath.Join(id, name))
		if e != nil {
			return fail(invalid)
		}
		defer f.Close()
		hash, e := audioDigest(f, nil)
		if e != nil {
			return fail(invalid)
		}
		if phase == "start" {
			if hash != task["preparedHash"] {
				return fail(invalid)
			}
			return object{"next": "head", "timeout": 90000}
		}
		if phase != "get" && phase != "verify" {
			return fail("补传步骤无效")
		}
		result := dav(object{"cmd": "upload", "hash": hash, "original": task["originalHash"], "prepared": task["preparedHash"], "tag": m["tag"], "verify": phase == "verify"}).(string)
		if result == "write" {
			return object{"next": "write", "timeout": 120000}
		}
		if result == "done" {
			return object{"next": "done"}
		}
		return fail(result)
	case "prepare":
		task = obj(m, "task")
		name, _ := dav(object{"cmd": "prepare", "title": task["title"], "extension": m["extension"]}).(string)
		if !davUUID.MatchString(id) || name == "" || !filepath.IsLocal(name) || filepath.Base(name) != name {
			return fail("文件名无效")
		}
		src, err := os.Open(val(m, "file"))
		if err != nil {
			return fail(invalid)
		}
		defer src.Close()
		if root.Mkdir(id, 0700) != nil {
			return fail("无法创建本地待上传目录")
		}
		hash, err := stageAudio(root, src, filepath.Join(id, name))
		if err != nil {
			root.Remove(id)
			return fail("本地待上传文件保存失败")
		}
		task["fileName"], task["preparedHash"] = name, hash
		tasks = append(tasks, task)
	case "export":
		if m["active"] == id {
			return fail("此任务正在上传，请等待上传结束后再导出")
		}
		if task == nil {
			return fail("待补传任务已不存在")
		}
		name := val(task, "fileName")
		if !davUUID.MatchString(id) || !filepath.IsLocal(name) || filepath.Base(name) != name || strings.ContainsAny(name, "/\\") {
			return fail(invalid)
		}
		f, err := root.Open(filepath.Join(id, name))
		if err != nil {
			return fail(invalid)
		}
		defer f.Close()
		folder, err := os.MkdirTemp(dir, ".export-")
		if err != nil {
			return fail("无法准备临时文件")
		}
		hash, err := stageAudio(root, f, filepath.Join(filepath.Base(folder), name))
		if err != nil || hash != task["preparedHash"] {
			os.Remove(filepath.Join(folder, name))
			os.Remove(folder)
			return fail(invalid)
		}
		return object{"copy": filepath.Join(folder, name)}
	case "error":
		if task != nil {
			task["error"] = m["message"]
		}
	case "done":
		kept := []any{}
		for _, v := range tasks {
			if get(v, "id") != id {
				kept = append(kept, v)
			}
		}
		tasks = kept
	default:
		return nil
	}
	b, err := json.Marshal(tasks)
	if err != nil || atomicText(root, "tasks.json", string(b)) != nil {
		if m["cmd"] == "prepare" {
			root.Remove(filepath.Join(id, val(task, "fileName")))
			root.Remove(id)
		}
		return fail("无法保存待补传任务")
	}
	return object{"tasks": tasks}
}
