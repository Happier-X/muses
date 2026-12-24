package contract

type ScriptMethod struct{ Action, Key, Method, Argument, Result, Notice string }

var ScriptMethods = []ScriptMethod{
	{"MUSIC_URL", "musicUrl", "getMusicUrl", "String", "LxMusicUrl", "InvalidUrl"},
	{"LYRIC", "lyric", "getLyric", "LxLyric", "LxLyric", "InvalidLyric"},
	{"PIC", "pic", "getPic", "String", "LxPic", "InvalidCover"},
}
var ScriptFailures = []struct {
	Name  string
	Cause bool
}{
	{"ScriptInitFailed", true}, {"ScriptRuntimeError", true}, {"Timeout", false}, {"UnsupportedRequest", false},
}

const ScriptMaxSleep = 60000

var ScriptCallbacks = []struct {
	Name   string
	Async  bool
	Inputs []string
}{
	{"send", false, []string{"String", "String"}},
	{"http", true, []string{"String", "String"}},
	{"sleep", true, []string{"Number"}},
	{"resolve", false, []string{"String", "String"}},
	{"reject", false, []string{"String", "String"}},
	{"log", false, []string{"String", "String"}},
}
