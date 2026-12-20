//go:build ignore

// Run from this directory: go run generate.go [-check].
//
// Writes notices.txt: iris's LICENSE and NOTICE, Go's licence, and the
// licence files of every module the oss edition links on the release's
// operating systems. Where online/ exists (the online edition's package,
// which the oss source leaves out) it also writes online/notices.txt: the
// modules only the online edition links. -check refuses stale files instead.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// The operating systems the release builds for; a module one of them alone
// links is still in the release.
var releaseOS = []string{"darwin", "linux", "windows"}

var licenceFile = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice)([.-].*)?$`)

const rule = "\n\n------------------------------------------------------------------------------\n\n"

func main() {
	check := flag.Bool("check", false, "Refuse stale files instead of writing them")
	flag.Parse()
	if err := generate(*check); err != nil {
		fmt.Fprintln(os.Stderr, "notices:", err)
		os.Exit(1)
	}
}

func generate(check bool) error {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		return err
	}
	// The oss edition is built from its own tree, outside any go.work.
	oss, err := linked(root, "oss", "GOWORK=off")
	if err != nil {
		return err
	}
	own, err := section("iris (https://github.com/irisbooks/iris)", filepath.Join(root, "LICENSE"), filepath.Join(root, "NOTICE"))
	if err != nil {
		return err
	}
	goroot, err := output(root, nil, "env", "GOROOT")
	if err != nil {
		return err
	}
	golang, err := section("Go (https://go.dev)", filepath.Join(strings.TrimSpace(goroot), "LICENSE"))
	if err != nil {
		return err
	}
	text, err := notices([]string{own, golang}, oss, nil)
	if err != nil {
		return err
	}
	if err := write("notices.txt", text, check); err != nil {
		return err
	}
	if _, err := os.Stat("online"); err != nil {
		return nil
	}
	online, err := linked(root, "")
	if err != nil {
		return err
	}
	text, err = notices(nil, online, oss)
	if err != nil {
		return err
	}
	return write(filepath.Join("online", "notices.txt"), text, check)
}

// linked maps each module ./cmd/iris links with tags to its directory.
func linked(root, tags string, env ...string) (map[string]string, error) {
	modules := map[string]string{}
	for _, goos := range releaseOS {
		out, err := output(root, append(env, "GOOS="+goos, "CGO_ENABLED=0"), "list", "-deps", "-tags", tags,
			"-f", "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Dir}}{{end}}{{end}}", "./cmd/iris")
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			if path, dir, ok := strings.Cut(line, "\t"); ok {
				modules[path] = dir
			}
		}
	}
	return modules, nil
}

// notices joins the leading sections and one section per module in
// modules but not in except, by module path.
func notices(leading []string, modules, except map[string]string) (string, error) {
	var paths []string
	for path := range modules {
		if _, skip := except[path]; !skip {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	sections := leading
	for _, path := range paths {
		entries, err := os.ReadDir(modules[path])
		if err != nil {
			return "", err
		}
		var files []string
		for _, entry := range entries {
			if !entry.IsDir() && licenceFile.MatchString(entry.Name()) {
				files = append(files, filepath.Join(modules[path], entry.Name()))
			}
		}
		if len(files) == 0 {
			return "", fmt.Errorf("%s has no licence file at its root", path)
		}
		s, err := section(path, files...)
		if err != nil {
			return "", err
		}
		sections = append(sections, s)
	}
	if len(sections) == 0 {
		return "", nil
	}
	return strings.Join(sections, rule) + "\n", nil
}

func section(title string, files ...string) (string, error) {
	parts := []string{title}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return "", err
		}
		parts = append(parts, strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n")))
	}
	return strings.Join(parts, "\n\n"), nil
}

func output(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go %s: %v\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return string(out), nil
}

func write(path, text string, check bool) error {
	if check {
		current, err := os.ReadFile(path)
		if err != nil || string(current) != text {
			return fmt.Errorf("%s is stale: run go run generate.go in internal/notices", path)
		}
		return nil
	}
	return os.WriteFile(path, []byte(text), 0o644)
}
