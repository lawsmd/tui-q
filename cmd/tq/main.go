// Command tq is the stock tui-q binary. It runs the core with no instance
// code: on the local tickets of the folder it is started in, or on the
// profile TQ_PROFILE names. "tq demo" shows the demo profile beside this
// file, with tickets made up for it.
package main

import (
	_ "embed"
	"fmt"
	"os"

	"github.com/lawsmd/tui-q/tuiq"
)

//go:embed profile.toml
var demoProfile string

func main() {
	if err := tuiq.Run(tuiq.WithDemo(demoProfile)); err != nil {
		fmt.Fprintln(os.Stderr, "tq:", err)
		os.Exit(1)
	}
}
