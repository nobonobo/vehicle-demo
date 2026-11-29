// Command coursegen generates a procedural course for
// the vehicle demo and writes it as a GLB in the same
// format as the Blender-authored course.glb it can
// replace.
//
// Each course pattern lives in its own subpackage
// (touge is the mountain-pass course) and supplies a
// gen.Spec; the shared generator in the gen subpackage
// does the building. Select a pattern with -pattern.
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"

	"example.com/nobo/vehicle-demo/cmd/coursegen/gen"
	"example.com/nobo/vehicle-demo/cmd/coursegen/sss"
	"example.com/nobo/vehicle-demo/cmd/coursegen/touge"
)

// patterns maps a -pattern name to the subpackage
// Spec that defines the course.
var patterns = map[string]func() gen.Spec{
	"touge": touge.Spec,
	"sss":   sss.Spec,
}

func main() {
	pattern := flag.String("pattern", "touge", "course pattern to generate")
	ref := flag.String("ref", "resources/raw/models/course.glb", "reference GLB for the asphalt texture and materials")
	out := flag.String("out", "resources/raw/models/course.glb", "output GLB")
	preview := flag.String("preview", "", "optional preview PNG path")
	probex := flag.Float64("probex", 0, "debug: terrain probe X (with -probez)")
	probez := flag.Float64("probez", 0, "debug: terrain probe Z (with -probex)")
	flag.Parse()

	specFn, ok := patterns[*pattern]
	if !ok {
		names := make([]string, 0, len(patterns))
		for name := range patterns {
			names = append(names, name)
		}
		sort.Strings(names)
		fmt.Fprintf(os.Stderr, "unknown pattern %q (available: %v)\n", *pattern, names)
		os.Exit(1)
	}
	err := gen.Generate(specFn(), gen.Options{
		Ref:      *ref,
		Out:      *out,
		Preview:  *preview,
		ProbeSet: *probex != 0 || *probez != 0,
		ProbeX:   *probex,
		ProbeZ:   *probez,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
