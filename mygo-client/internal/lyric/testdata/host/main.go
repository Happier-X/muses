package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"muses/mygo-client/internal/lyric"
	"muses/mygo-client/internal/metadata"
	"os"
)

func main() {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(nil, 16<<20)
	for scanner.Scan() {
		data := scanner.Bytes()
		var cmd struct{ Op, Directory string }
		json.Unmarshal(data, &cmd)
		if cmd.Op == "audioCache" {
			fmt.Println(string(metadata.AudioCache(data, cmd.Directory)))
			continue
		}
		if cmd.Op == "scriptStore" {
			fmt.Println(string(metadata.Scripts(data, cmd.Directory)))
			continue
		}
		dispatch := lyric.Dispatch
		if cmd.Op == "metadata" {
			dispatch = metadata.Dispatch
		}
		fmt.Println(string(dispatch(data)))
	}
}
