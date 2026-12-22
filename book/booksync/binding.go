// Package booksync keeps the sync state under a book's .iris/: the lock that
// lets one writer at it, the endpoint and book it belongs to, and what happens
// to it when the book's identity changes.
package booksync

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/jsonx"
)

// Binding scopes every receipt, queue, cursor, mirror and snapshot together.
type Binding struct {
	Version  int    `json:"version"`
	Endpoint string `json:"endpoint"`
	BookID   string `json:"book_id"`
}

func NormalizeEndpoint(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", fmt.Errorf("invalid sync endpoint: %w", err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("sync endpoint must be an HTTP(S) base URL without credentials, query or fragment")
	}
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = strings.TrimRight(u.RawPath, "/")
	return u.String(), nil
}

func desiredBinding(endpoint, id string) (Binding, error) {
	e, err := NormalizeEndpoint(endpoint)
	return Binding{Version: 1, Endpoint: e, BookID: id}, err
}

// CheckBinding never creates or modifies state. Unbound legacy state is
// deliberately unusable offline: its endpoint cannot be established safely.
func CheckBinding(root, endpoint, id string) error {
	want, err := desiredBinding(endpoint, id)
	if err != nil {
		return err
	}
	if cfg, err := book.ReadTransportConfig(root); err == nil {
		if cfg.BookID != id {
			return fmt.Errorf("book identity changed; rebuild the sync client")
		}
		if cfg.Archived {
			return fmt.Errorf("archive is read-only; refusing sync")
		}
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	p := filepath.Join(root, ".iris", "sync")
	if info, err := os.Lstat(p); err != nil {
		return err
	} else if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("unsafe sync directory: %s", p)
	}
	b, err := os.ReadFile(filepath.Join(p, "binding.json"))
	if err != nil {
		return err
	}
	var got Binding
	if err := jsonv2.Unmarshal(b, &got); err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("sync state belongs to another endpoint or book; run iris sync to initialize this connection")
	}
	return nil
}

// PrepareBinding requires Lock. Unknown or mismatched state is retained
// in a sibling backup before creating a fresh connection. Never reuse it.
func PrepareBinding(root, endpoint, id string) error {
	want, err := desiredBinding(endpoint, id)
	if err != nil {
		return err
	}
	if err := CheckBinding(root, endpoint, id); err == nil {
		return nil
	}
	if cfg, err := book.ReadTransportConfig(root); err == nil {
		if cfg.BookID != id {
			return fmt.Errorf("book identity changed; rebuild the sync client")
		}
		if cfg.Archived {
			return fmt.Errorf("archive is read-only; refusing sync")
		}
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	p := filepath.Join(root, ".iris", "sync")
	backup, err := archiveSyncForRelink(p)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(p, 0o700); err == nil {
		var body []byte
		body, err = jsonx.Marshal(want, jsontext.WithIndent("  "))
		if err == nil {
			err = book.WriteFileAtomic(filepath.Join(p, "binding.json"), append(body, '\n'))
		}
	}
	if err != nil && backup != "" {
		_ = os.RemoveAll(p)
		if restoreErr := os.Rename(backup, p); restoreErr != nil {
			return fmt.Errorf("binding: %w; restore failed: %v (backup %s)", err, restoreErr, backup)
		}
	}
	return err
}
