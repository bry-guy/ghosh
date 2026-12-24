// Command leh checks a program's Local Echo Hints.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/bry-guy/ghossh/internal/client"
)

func main() {
	first := flag.String("first", "", `keys that get to an empty text field, such as "i" in vim`)
	flag.Usage = func() {
		fmt.Fprint(os.Stderr, "usage: leh [-first keys] program [args]\n\nTypes into the program and compares what its hints promise with what it draws.\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := client.Check(os.Stdout, flag.Args(), *first); err != nil {
		fmt.Fprintln(os.Stderr, "leh:", err)
		os.Exit(1)
	}
}
