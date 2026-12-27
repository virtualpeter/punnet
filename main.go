package main

import (
	"fmt"
	"os"

	"punnet/internal/cli"
)

func main() {
	if err := cli.Run(os.Args[1:], punnetVersion()); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
