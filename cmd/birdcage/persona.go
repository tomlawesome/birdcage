package main

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/tomlawesome/birdcage/build/opencanary/personas"
	"github.com/tomlawesome/birdcage/internal/persona"
)

// runPersona is `birdcage persona render --persona <name> --hostname <h>
// --address <a>` (#141, ADR-0019): it prints the OpenCanary conf for a lure
// persona on stdout, from the persona files embedded in the binary.
func runPersona(args []string, stdout io.Writer) error {
	if len(args) == 0 || args[0] != "render" {
		return fmt.Errorf("usage: birdcage persona render --persona <name> --hostname <hostname> --address <address>")
	}
	fs := flag.NewFlagSet("persona render", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	name := fs.String("persona", "nas", "persona to render")
	hostname := fs.String("hostname", "", "the canary's hostname")
	address := fs.String("address", "", "the canary's address")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	names, err := persona.Names(personas.FS)
	if err != nil {
		return err
	}
	conf, err := persona.Render(personas.FS, *name, *hostname, *address)
	if err != nil {
		return fmt.Errorf("%w (personas: %s)", err, strings.Join(names, ", "))
	}
	_, err = stdout.Write(append(conf, '\n'))
	return err
}
