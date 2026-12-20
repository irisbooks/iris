// Command overlaybundle builds and verifies released overlay bundles for
// scripts/publish-overlay.sh, with the same code local clients
// load them through — so what gets published is exactly what clients
// accept.
//
//	go run ./internal/tools/overlaybundle build  --dir <checkout> --id <id> --out <file>
//	go run ./internal/tools/overlaybundle verify --pin <id>@<version> --tar <file> --sig <file.minisig>
//	go run ./internal/tools/overlaybundle catalog --issued <RFC 3339> --out <catalog.json> [--previous <catalog.json>] <pin>=<bundle> ...
//	go run ./internal/tools/overlaybundle verify-catalog --catalog <catalog.json> [--after <published catalog.json> | --first] [<pin>=<bundle> ...]
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"

	"github.com/irisbooks/iris/overlay"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "build":
		err = build(os.Args[2:])
	case "verify":
		err = verify(os.Args[2:])
	case "catalog":
		err = catalog(os.Args[2:])
	case "verify-catalog":
		err = verifyCatalog(os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "overlaybundle: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: overlaybundle build --dir <checkout> --id <id> --out <file>")
	fmt.Fprintln(os.Stderr, "       overlaybundle verify --pin <id>@<version> --tar <file> --sig <file.minisig>")
	fmt.Fprintln(os.Stderr, "       overlaybundle catalog --issued <RFC 3339> --out <catalog.json> [--previous <catalog.json>] <pin>=<bundle> ...")
	fmt.Fprintln(os.Stderr, "       overlaybundle verify-catalog --catalog <catalog.json> [--after <published catalog.json> | --first] [<pin>=<bundle> ...]")
	os.Exit(2)
}

// build finds a root or region-grouped package, then writes the same <id>/
// bundle layout after checking its golden suites on this engine.
func build(args []string) error {
	fs := flag.NewFlagSet("build", flag.ExitOnError)
	dir := fs.String("dir", "", "checkout of the overlays repo")
	id := fs.String("id", "", "overlay id")
	out := fs.String("out", "", "bundle file to write")
	_ = fs.Parse(args)
	if *dir == "" || *id == "" || *out == "" {
		usage()
	}
	fsys, err := sourceFS(os.DirFS(*dir), *id)
	if err != nil {
		return err
	}
	o, err := overlay.Load(fsys, *id)
	if err != nil {
		return err
	}
	res, err := o.Tests(overlay.RunContext{})
	if err != nil {
		return err
	}
	for _, r := range res {
		if !r.Passed() {
			return fmt.Errorf("%s fails %s/%s: %v", o.Pin(), r.Suite, r.Name, r.Failures)
		}
	}
	var buf bytes.Buffer
	if err := overlay.WriteBundle(&buf, fsys, *id); err != nil {
		return err
	}
	if err := os.WriteFile(*out, buf.Bytes(), 0o644); err != nil {
		return err
	}
	fmt.Printf("%s: %d golden cases pass; bundle %d bytes\n", o.Pin(), len(res), buf.Len())
	return nil
}

// sourceFS removes the optional source-only region directory from bundle paths.
func sourceFS(fsys fs.FS, id string) (fs.FS, error) {
	if !overlay.ValidPin(id + "@1") {
		return nil, fmt.Errorf("invalid overlay id %q", id)
	}
	matches, err := fs.Glob(fsys, "*/"+id+"/overlay.yaml")
	if err != nil {
		return nil, err
	}
	if _, err := fs.Stat(fsys, id+"/overlay.yaml"); err == nil {
		matches = append(matches, id+"/overlay.yaml")
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if len(matches) != 1 {
		return nil, fmt.Errorf("expected one source directory for %s, found %d", id, len(matches))
	}
	return fs.Sub(fsys, path.Dir(path.Dir(matches[0])))
}

// verify loads a signed bundle exactly as a client would, against the
// release key built into this module.
func verify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	pin := fs.String("pin", "", "<id>@<version>")
	tarPath := fs.String("tar", "", "bundle")
	sigPath := fs.String("sig", "", "signature")
	_ = fs.Parse(args)
	if *pin == "" || *tarPath == "" || *sigPath == "" {
		usage()
	}
	tarGz, err := os.ReadFile(*tarPath)
	if err != nil {
		return err
	}
	sig, err := os.ReadFile(*sigPath)
	if err != nil {
		return err
	}
	o, _, err := overlay.LoadBundle(tarGz, sig, *pin, overlay.ReleasePublicKey)
	if err != nil {
		return err
	}
	fmt.Printf("%s verifies against the release key\n", o.Pin())
	return nil
}

// releaseKey verifies a previous index; tests swap in a throwaway key.
var releaseKey = overlay.ReleasePublicKey

// catalog writes the package index after a release: the published index
// (verified against the release key, its .minisig beside it) plus the given
// bundles, at the next serial. Without --previous it starts at serial 1.
// The bundles are read unsigned, as a candidate's are before signing; the
// index's own signature then covers what it says about them.
func catalog(args []string) error {
	fs := flag.NewFlagSet("catalog", flag.ExitOnError)
	previous := fs.String("previous", "", "published catalog.json, with catalog.json.minisig beside it")
	issued := fs.String("issued", "", "when the index is issued (RFC 3339)")
	out := fs.String("out", "", "catalog.json to write")
	_ = fs.Parse(args)
	if *issued == "" || *out == "" || (fs.NArg() == 0 && *previous == "") {
		usage()
	}
	at, err := time.Parse(time.RFC3339, *issued)
	if err != nil {
		return fmt.Errorf("--issued: %w", err)
	}
	var base overlay.Catalog
	if *previous != "" {
		data, err := os.ReadFile(*previous)
		if err != nil {
			return err
		}
		sig, err := os.ReadFile(*previous + ".minisig")
		if err != nil {
			return err
		}
		c, err := overlay.LoadCatalog(data, sig, releaseKey)
		if err != nil {
			return err
		}
		base = *c
	}
	entries := make([]overlay.CatalogEntry, 0, fs.NArg())
	for _, arg := range fs.Args() {
		pin, file, ok := strings.Cut(arg, "=")
		if !ok {
			return fmt.Errorf("%q is not <pin>=<bundle>", arg)
		}
		tarGz, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		e, err := overlay.CatalogEntryFor(tarGz, pin)
		if err != nil {
			return err
		}
		entries = append(entries, e)
	}
	next, err := base.Next(at, entries...)
	if err != nil {
		return err
	}
	data, err := next.Encode()
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		return err
	}
	fmt.Printf("%s: serial %d lists %d package versions\n", *out, next.Serial, len(next.Packages))
	return nil
}

// readSignedCatalog loads path and path.minisig as a client would.
func readSignedCatalog(path string) (*overlay.Catalog, []byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	sig, err := os.ReadFile(path + ".minisig")
	if err != nil {
		return nil, nil, err
	}
	c, err := overlay.LoadCatalog(data, sig, releaseKey)
	return c, data, err
}

// verifyCatalog checks a signed index as clients will read it: the release
// key, each named bundle's exact bytes, and, with --after, that it follows the
// published index (the next serial, or the same bytes when a publish is
// retried). --first requires serial 1, for when none is published yet.
func verifyCatalog(args []string) error {
	fs := flag.NewFlagSet("verify-catalog", flag.ExitOnError)
	path := fs.String("catalog", "", "catalog.json, with catalog.json.minisig beside it")
	after := fs.String("after", "", "the published catalog.json it must follow, with its .minisig beside it")
	first := fs.Bool("first", false, "no index is published yet")
	_ = fs.Parse(args)
	if *path == "" || (*after != "" && *first) {
		usage()
	}
	c, data, err := readSignedCatalog(*path)
	if err != nil {
		return err
	}
	for _, arg := range fs.Args() {
		pin, file, ok := strings.Cut(arg, "=")
		if !ok {
			return fmt.Errorf("%q is not <pin>=<bundle>", arg)
		}
		tarGz, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		e, listed := c.Entry(pin)
		if !listed {
			return fmt.Errorf("package index serial %d does not list %s", c.Serial, pin)
		}
		if err := e.Matches(tarGz); err != nil {
			return err
		}
	}
	switch {
	case *first && c.Serial != 1:
		return fmt.Errorf("no package index is published, so this one must be serial 1, not %d", c.Serial)
	case *after != "":
		published, publishedData, err := readSignedCatalog(*after)
		if err != nil {
			return fmt.Errorf("published package index: %w", err)
		}
		same := c.Serial == published.Serial && bytes.Equal(data, publishedData)
		if c.Serial != published.Serial+1 && !same {
			return fmt.Errorf("package index serial %d does not follow the published serial %d; prepare the release again", c.Serial, published.Serial)
		}
	}
	fmt.Printf("%s: serial %d verifies against the release key\n", *path, c.Serial)
	return nil
}
