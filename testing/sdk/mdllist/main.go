// Command mdllist prints every .mdl path inside a VPK, one per line, sorted.
// The SDK test runner feeds the list to the tfd_loadmodels console command.
package main

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"tfsweep/internal/vpk"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: mdllist <file.vpk>")
		os.Exit(2)
	}
	a, err := vpk.Open(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer a.Close()

	var paths []string
	for _, p := range a.Paths() {
		if strings.HasSuffix(p, ".mdl") {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	for _, p := range paths {
		fmt.Println(p)
	}
}
