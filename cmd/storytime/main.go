package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/CLBRITTON2/storytime/internal/cli"
)

func main() {
	err := cli.Run(os.Args[1:])
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return
	}
	fmt.Fprintf(os.Stderr, "storytime: %v\n", err)
	os.Exit(1)
}
