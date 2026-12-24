package main

import (
	"bufio"
	"fmt"
	"muses/mygo-client/internal/transfer"
	"os"
)

func main() {
	var m transfer.Manager
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(nil, 1<<20)
	for scanner.Scan() {
		fmt.Println(string(m.Dispatch(scanner.Bytes(), os.Args[1])))
	}
}
