package main

import (
	"io"
	"muses/mygo-client/internal/lyric"
	"os"
)

func main() {
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		panic(err)
	}
	if _, err = os.Stdout.Write(lyric.Dispatch(data)); err != nil {
		panic(err)
	}
}
