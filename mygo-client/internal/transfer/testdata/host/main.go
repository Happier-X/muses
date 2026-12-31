package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"muses/mygo-client/internal/transfer"
	"os"
)

func main() {
	var m transfer.Manager
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(nil, 1<<20)
	for scanner.Scan() {
		var header struct{ Op string }
		if json.Unmarshal(scanner.Bytes(), &header) == nil && header.Op == "downloadCache" {
			fmt.Println(string(transfer.CacheReply(context.Background(), scanner.Bytes(), os.Args[1])))
		} else {
			fmt.Println(string(m.Dispatch(scanner.Bytes(), os.Args[1])))
		}
	}
}
