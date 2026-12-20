package main

import (
	"os"
	"path/filepath"
	"strings"
)

// filepathWalkMD walks root and invokes fn for each .md file found.
// Missing root is treated as empty. Dot-files are skipped.
func filepathWalkMD(root string, fn func(path string) error) error {
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if info.IsDir() {
			return nil
		}
		name := info.Name()
		if strings.HasPrefix(name, ".") {
			return nil
		}
		if !strings.HasSuffix(name, ".md") {
			return nil
		}
		return fn(path)
	})
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
