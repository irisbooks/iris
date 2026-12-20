// Package userconfig locates the per-user iris directory, where iris keeps
// what belongs to the person rather than to a book: settings, prices, the
// package cache and trust records, and the online edition's sign-in.
package userconfig

import (
	"os"
	"path/filepath"
)

// TokenFileEnv names a sign-in token file. Its folder is the per-user
// directory, so a test or a second profile moves every per-user file at once,
// in either edition.
const TokenFileEnv = "IRISBOOKS_TOKEN_FILE"

// Dir is the per-user iris directory: the folder of $IRISBOOKS_TOKEN_FILE when
// it is set, otherwise ~/.config/irisbooks.
func Dir() (string, error) {
	if p := os.Getenv(TokenFileEnv); p != "" {
		return filepath.Dir(p), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "irisbooks"), nil
}
