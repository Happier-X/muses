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
		var cmd struct{ Op string }
		json.Unmarshal(data, &cmd)
		dispatch := lyric.Dispatch
		if cmd.Op == "metadata" {
			dispatch = metadata.Dispatch
		}
		fmt.Println(string(dispatch(data)))
	}
}
