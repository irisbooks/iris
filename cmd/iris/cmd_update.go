package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	binaryupdate "github.com/irisbooks/iris/internal/update"
)

type updateReport struct {
	binaryupdate.Release
	ExecutablePath  string   `json:"executablePath"`
	PathExecutable  string   `json:"pathExecutable,omitempty"`
	PathMismatch    bool     `json:"pathMismatch"`
	DownloadURL     string   `json:"downloadURL,omitempty"`
	UpdateCommand   []string `json:"updateCommand,omitempty"`
	Instructions    string   `json:"instructions"`
	Updated         bool     `json:"updated"`
	RestartRequired bool     `json:"restartRequired"`
	Error           string   `json:"error,omitempty"`
}

// releaseClient builds the release client for the update features:
// updateClient, or onlineUpdateClient in the online edition.
var releaseClient = updateClient

// ossAsset is the oss edition's binary name before _<os>_<arch>.
const ossAsset = "iris-oss"

// updateClient downloads the oss edition's own binaries from the GitHub
// releases, never from irisbooks.io. IRIS_DL_BASE, a test or staging host,
// replaces them.
func updateClient() *binaryupdate.Client {
	c := binaryupdate.NewGitHubClient("")
	if base := os.Getenv("IRIS_DL_BASE"); base != "" {
		c = binaryupdate.NewClient(base)
	}
	c.Asset = ossAsset
	return c
}

func executablePath() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(p)
}

func checkUpdate(ctx context.Context, c *binaryupdate.Client, self string) updateReport {
	r := updateReport{ExecutablePath: self}
	if p, err := exec.LookPath("iris"); err == nil {
		if p, err = filepath.Abs(p); err == nil {
			if resolved, err := filepath.EvalSymlinks(p); err == nil {
				p = resolved
			}
			r.PathExecutable = p
			r.PathMismatch = p != self
			// Windows paths may differ only in casing. Compare file identity
			// when both exist so that is not reported as a second executable.
			if running, err := os.Stat(self); err == nil {
				if onPath, err := os.Stat(p); err == nil {
					r.PathMismatch = !os.SameFile(running, onPath)
				}
			}
		}
	}
	release, err := c.Check(ctx, version)
	r.Release = release
	if err != nil {
		r.Error = err.Error()
	}
	if r.LatestVersion != "" {
		r.DownloadURL = c.DownloadURL(r.LatestVersion)
	}
	r.UpdateCommand = []string{self, "update"}
	r.Instructions = "Run the executable at executablePath with 'update'. Then run 'iris onboard' in your book to refresh agent guidance, and 'iris --version' to verify the running version."
	if r.Status == "development" {
		source := "from https://github.com/irisbooks/iris/releases"
		if edition == "online" {
			source = "with the IrisBooks installer"
		}
		r.Instructions = "This is a development or prerelease build; automatic replacement is disabled. Install a stable release separately " + source + ", then run its 'onboard' command in your book."
	}
	if r.PathMismatch {
		r.Instructions += " PATH resolves to a different executable; reconcile PATH so 'iris' runs the updated one, or run the updated executable's 'onboard --install-path'."
	}
	return r
}

func cmdUpdate(args []string) int { return runUpdate(args, os.Stdout, os.Stderr) }

func runUpdate(args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("iris update", flag.ContinueOnError)
	fs.SetOutput(errOut)
	check := fs.Bool("check", false, "Check the latest published version without installing")
	jsonOut := addJSONFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: iris update [--check] [--json]")
		fmt.Fprintln(fs.Output(), "Check or install the latest stable release. Replaces the running executable after signature, checksum and version verification.")
		fmt.Fprintln(fs.Output(), "Bookkeeping commands never check the network implicitly.")
	}
	if err := parseFlagsTo(fs, args, out); err == flag.ErrHelp {
		return 0
	} else if err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fs.Usage()
		return 2
	}
	self, err := executablePath()
	if err != nil {
		fmt.Fprintf(errOut, "iris update: %v\n", err)
		return 1
	}
	c := releaseClient()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	r := checkUpdate(ctx, c, self)
	cancel()
	if r.Error == "" && !*check {
		switch {
		case r.UpdateAvailable == nil:
			r.Error = "cannot automatically replace a development or prerelease build"
		case *r.UpdateAvailable:
			if !*jsonOut {
				fmt.Fprintf(errOut, "Downloading and verifying iris %s...\n", r.LatestVersion)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			err := c.Install(ctx, self, r.LatestVersion)
			cancel()
			if err != nil {
				r.Error = err.Error()
			} else {
				r.Updated = true
				r.RestartRequired = true
				r.Status = "updated"
			}
		}
	}
	if *jsonOut {
		if err := writeOutputJSON(out, r); err != nil {
			fmt.Fprintf(errOut, "iris update: %v\n", err)
			return 1
		}
	} else {
		fmt.Fprintf(out, "iris %s — %s\nExecutable: %s\n", r.CurrentVersion, strings.ReplaceAll(r.Status, "_", " "), self)
		if r.LatestVersion != "" {
			fmt.Fprintf(out, "Latest stable: %s\n", r.LatestVersion)
		}
		if r.Updated {
			fmt.Fprintf(out, "Installed %s.\n", r.LatestVersion)
		}
		fmt.Fprintln(out, r.Instructions)
		if r.Error != "" {
			fmt.Fprintf(errOut, "iris update: %s\n", r.Error)
		}
	}
	if r.Error != "" {
		return 1
	}
	return 0
}
