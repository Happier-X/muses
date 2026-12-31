package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDecoderPlaybackAndSeek(t *testing.T) {
	if _, err := decoderTool("ffmpeg.exe"); err != nil {
		t.Skip("缺少 FFmpeg 解码器")
	}
	// 四秒单声道样本，覆盖播放使用的重采样、声道转换和管道输出。
	path := testWave(t, t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, path)
	}))
	defer server.Close()
	for kind, input := range map[string]string{"file": path, "http": server.URL + "/audio.wav"} {
		t.Run(kind, func(t *testing.T) {
			track, err := newDecodedTrack(kind, input)
			if err != nil {
				t.Fatal(err)
			}
			defer track.Close()
			buf := make([]float32, 2*decodedSampleRate)
			if n, err := track.Read(buf); n != len(buf) || err != nil {
				t.Fatal("首秒播放失败", n, err)
			}
			if err := track.SetPosition(3 * decodedSampleRate); err != nil {
				t.Fatal(err)
			}
			if n, err := track.Read(buf); n != len(buf) || err != nil {
				t.Fatal("跳转至最后一秒失败", n, err)
			}
			if n, err := track.Read(buf); n != 0 || err != io.EOF || track.failed.Load() {
				t.Fatal("播放未正常结束", n, err)
			}
		})
	}
}
