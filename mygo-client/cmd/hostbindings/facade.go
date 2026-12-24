package main

import (
	"bytes"
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

// 把宿主扩展函数绑定到命令，字段使用协议名匹配；相同的参数名直接透传。
type facade struct {
	pkg, method, params, command string
	fields                       map[string]string
}

var facades = []facade{
	{"model", "classifyAudioQuality", "lossless:Boolean bitDepth:Int sampleRate:Int bitrateKbps:Long", "audioClassify", map[string]string{"bitrate": "bitrateKbps"}},
	{"model", "decodeWebDavSourcePaths", "path:String?", "destinationPaths", nil},
	{"model", "buildWebDavUrl", "serverUrl:String path:String", "destinationUrl", map[string]string{"server": "serverUrl"}},
	{"model.download", "downloadBaseName", "track:DownloadTrack", "destinationName", map[string]string{"title": "track.title", "artist": "track.artist"}},
	{"model.online", "OnlineTrackRef.expectedDurationMs", "", "audioDuration", map[string]string{"info": "musicInfoJson"}},
	{"model.online", "isTruncatedOnlineAudio", "actualMs:Long? expectedMs:Long?", "sessionPlanDuration", map[string]string{"actual": "actualMs", "expected": "expectedMs"}},
	{"model.online", "OnlineTrackRef.encode", "", "playbackUri", map[string]string{"doc": "this"}},
	{"model.playback", "com.muses.player.core.model.Song.toRecentPlayEntry", "playedAt:Long", "listeningFlowRecent", map[string]string{"song": "copy(lyrics = null)", "now": "playedAt"}},
	{"model.playback", "RecentPlayEntry.onlineSong", "", "listeningFlowHistory", map[string]string{"song": "this"}},
	{"model.playback", "com.muses.player.core.model.Song.toSavedOnlineSong", "", "listeningFlowSave", map[string]string{"song": "copy(lyrics = null)"}},
	{"scrape.writeback", "storageGrant", "path:String trees:List<String> primaryRoot:String file:Boolean", "storagePlanGrant", map[string]string{"trees": "com.muses.player.core.scrape.payload(trees)", "primary": "primaryRoot"}},
	{"scrape.writeback", "audioExtension", "name:String?", "storagePlanExtension", nil},
	{"scrape.writeback", "recoveryFailure", "started:Boolean restored:Boolean backup:String detail:String?", "storagePlanRecovery", nil},
	{"media.scanner", "DownloadAudioQuality.higherThan", "other:DownloadAudioQuality", "audioHigher", map[string]string{"actual": "this"}},
	{"client.download", "downloadQualityReport", "selected:com.muses.player.core.lxsdk.LxQuality format:String actual:com.muses.player.core.media.scanner.DownloadAudioQuality?", "audioReport", map[string]string{"key": "selected.key"}},
	{"lyrics.model", "timedLyricsJson", "lines:List<LyricLine>", "lyricTimed", nil},
}

func renderFacades(files map[string]*bytes.Buffer) {
	methods := map[string]contract.Method{}
	for _, m := range contract.Methods {
		methods[m.Name] = m
	}
	for _, f := range facades {
		m, ok := methods[f.command]
		if !ok {
			panic(f.command)
		}
		w := files[f.pkg]
		if w == nil {
			w = new(bytes.Buffer)
			fmt.Fprintf(w, "package %s\n", modelPackage(f.pkg))
			files[f.pkg] = w
		}
		args := []string{}
		for _, p := range m.Params() {
			expr := f.fields[p.Key]
			if expr == "" {
				expr = p.Key
			}
			args = append(args, p.Key+" = "+expr)
		}
		fmt.Fprintf(w, "\nfun %s(%s) =\n    com.muses.player.core.scrape.HostApi.%s.%s(%s)\n", f.method, strings.Join(strings.Fields(f.params), ", "), m.Domain(), m.Name, strings.Join(args, ", "))
	}
}
