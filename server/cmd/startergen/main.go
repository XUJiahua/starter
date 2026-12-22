// startergen only writes a new reviewable candidate directory. Never run in production.
package main

import (
	"flag"
	"fmt"
	"github.com/XUJiahua/starter/server/internal/starter/generator"
	"github.com/XUJiahua/starter/server/internal/starter/modulecontract"
	"os"
)

func run() error {
	flags := flag.NewFlagSet("startergen", flag.ContinueOnError)
	manifest := flags.String("manifest", "", "versioned module manifest")
	out := flags.String("out", "", "new candidate directory (parent must exist)")
	if err := flags.Parse(os.Args[1:]); err != nil {
		return err
	}
	if *manifest == "" || *out == "" || flags.NArg() != 0 {
		return fmt.Errorf("usage: startergen -manifest <file> -out <new-directory>")
	}
	m, err := modulecontract.Read(*manifest)
	if err != nil {
		return err
	}
	return generator.Generate(m, *out)
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("candidate generated; review before installation")
}
