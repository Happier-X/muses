package metadata

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func tagFailure(code, msg string) object { return object{"ok": false, "code": code, "message": msg} }
func fileChanged() object {
	return tagFailure("file_changed", "保存期间音频文件已被其他程序修改，已停止覆盖，请重新读取后再审核。")
}
func tagTransaction(m object) any {
	path := val(m, "file")
	switch m["cmd"] {
	case "stage":
		failed := func(f object) object { return object{"failure": f} }
		if info, e := os.Stat(path); e != nil || !info.Mode().IsRegular() {
			if m["expected"] != nil {
				return failed(tagFailure("review_changed", "审核后的音频文件已不可用，请重新读取后再审核。"))
			}
			return failed(tagFailure("write_failed", "本地音频文件不存在。"))
		}
		revision := fileRevision(m)
		if revision == nil {
			return failed(fileChanged())
		}
		if m["expected"] != nil && m["expected"] != revision {
			return failed(tagFailure("review_changed", "审核期间音频文件已变化，已停止保存，请重新读取后再审核。"))
		}
		tmp, e := verifiedTagCopy(path, ".muses-tags-*", revision)
		if errors.Is(e, errChanged) {
			return failed(fileChanged())
		}
		if e != nil {
			return failed(tagFailure("write_failed", "本地文件保存失败："+e.Error()))
		}
		return object{"path": tmp, "revision": revision}
	case "commit":
		if m["expected"] == nil || fileRevision(m) != m["expected"] {
			return fileChanged()
		}
		if m["fallback"] == true {
			return overwriteTags(path, val(m, "staged"), m["expected"])
		}
		return nil
	case "dav":
		server := obj(m, "server")
		if server["type"] != "WEBDAV" || str(server, "url") == "" {
			return object{"failure": tagFailure("no_password", "未找到歌曲所属的 WebDAV 音源，请重新扫描后重试。")}
		}
		plan := obj(davTarget(object{"server": server["url"], "path": m["path"]}))
		if plan == nil {
			return object{"failure": tagFailure("download_failed", "文件地址与当前网盘不匹配，请重新扫描后重试。")}
		}
		return plan
	case "upload":
		c := obj(m, "changes")
		cover := c["coverUri"]
		if cover == nil {
			cover = c["coverRemoteUrl"]
		}
		title := c["title"]
		if title == nil {
			title = m["title"]
		}
		return object{"title": title, "metadata": object{"title": c["title"], "artist": c["artist"], "album": c["album"], "coverUri": cover, "lyrics": c["lyrics"], "lyricsFormat": m["format"]}}
	case "result":
		switch m["kind"] {
		case "password":
			return tagFailure("no_password", "WebDAV 密码未配置，请到音源设置补全后重试。")
		case "temp":
			return tagFailure("download_failed", "创建临时文件失败: "+val(m, "message"))
		case "download":
			return tagFailure("download_failed", first(val(m, "message"), "下载 WebDAV 音频失败。"))
		case "pending":
			return tagFailure("pending_upload", "本地已保存，待上传。可到下载页手动补传。")
		case "local":
			return tagFailure("write_failed", "本地文件保存失败："+val(m, "message"))
		}
	}
	return nil
}

var errChanged = errors.New("建立副本期间文件发生变化")

func verifiedTagCopy(path, prefix string, revision any) (string, error) {
	src, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer src.Close()
	tmp, e := os.CreateTemp(filepath.Dir(path), prefix+filepath.Ext(path))
	if e != nil {
		return "", e
	}
	name := tmp.Name()
	digest, e := audioDigest(src, tmp)
	if e == nil {
		e = tmp.Sync()
	}
	if closing := tmp.Close(); e == nil {
		e = closing
	}
	if e == nil && !strings.HasSuffix(val(revision), "\n"+digest) {
		e = errChanged
	}
	if e != nil {
		os.Remove(name)
		return "", e
	}
	return name, nil
}

// 仅允许同一目录下的暂存副本。先校验备份，再通过已经核对身份的句柄覆盖。
// 恢复失败时保留备份，并将路径返回给用户。
func overwriteTags(path, staged string, revision any) any {
	fail := func(e error) object { return tagFailure("write_failed", "本地文件保存失败："+e.Error()) }
	if filepath.Dir(path) != filepath.Dir(staged) || !strings.HasPrefix(filepath.Base(staged), ".muses-tags-") {
		return fileChanged()
	}
	info, e := os.Lstat(staged)
	if e != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return fileChanged()
	}
	backup, e := verifiedTagCopy(path, ".muses-backup-*", revision)
	if errors.Is(e, errChanged) {
		return fileChanged()
	}
	if e != nil {
		return fail(e)
	}
	keep := false
	defer func() {
		if !keep {
			os.Remove(backup)
		}
	}()
	dst, e := os.OpenFile(path, os.O_RDWR, 0)
	if e != nil {
		return fail(e)
	}
	defer dst.Close()
	fi, e := dst.Stat()
	if e != nil {
		return fail(e)
	}
	current, e := os.Lstat(path)
	if e != nil || !os.SameFile(fi, current) || fileRevision(object{"file": path}) != revision {
		return fileChanged()
	}
	copyOver := func(source string) error {
		f, e := os.Open(source)
		if e != nil {
			return e
		}
		defer f.Close()
		if _, e = dst.Seek(0, 0); e != nil {
			return e
		}
		n, e := io.Copy(dst, f)
		if e != nil {
			return e
		}
		if e = dst.Truncate(n); e != nil {
			return e
		}
		return dst.Sync()
	}
	if e = copyOver(staged); e != nil {
		if restore := copyOver(backup); restore != nil {
			keep = true
			return fail(fmt.Errorf("%v，恢复失败，备份位于 %s", e, backup))
		}
		return fail(e)
	}
	return nil
}
