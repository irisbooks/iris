package creation

import (
	jsonv2 "encoding/json/v2"
	"fmt"
	"io/fs"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/booktext"
	"github.com/irisbooks/iris/jsonx"
)

const MaxFrozenSeedBytes = 512 << 10
const MaxSeedFiles = 128

type frozenFile struct {
	Path    string `json:"path"`
	Content []byte `json:"content"`
	SHA256  string `json:"sha256"`
}

// FreezeFiles records exact server-selected bytes and their hashes before any
// starter write. It is persisted in server-owned creation metadata, never
// trusted from a Book file or a client-supplied preset marker.
func FreezeFiles(files []book.SeedFile) (string, error) {
	if len(files) > MaxSeedFiles {
		return "", fmt.Errorf("frozen starter exceeds %d files", MaxSeedFiles)
	}
	bytes := 0
	for _, file := range files {
		bytes += len(file.Path) + len(file.Content)
		if bytes > MaxFrozenSeedBytes {
			return "", fmt.Errorf("frozen starter exceeds 512 KiB")
		}
	}
	rows := make([]frozenFile, len(files))
	for i, file := range files {
		raw := file.Content
		if !book.IsBinaryPath(file.Path) {
			raw = booktext.Canonicalize(raw)
		}
		rows[i] = frozenFile{Path: file.Path, Content: raw, SHA256: book.HashRawBytes(raw)}
	}
	raw, err := jsonx.Marshal(rows)
	if err != nil {
		return "", err
	}
	if _, err := ThawFiles(string(raw)); err != nil {
		return "", err
	}
	return string(raw), nil
}

func ThawFiles(raw string) ([]book.SeedFile, error) {
	if len(raw) > MaxFrozenSeedBytes {
		return nil, fmt.Errorf("frozen starter exceeds 512 KiB")
	}
	var rows []frozenFile
	if err := jsonv2.Unmarshal([]byte(raw), &rows, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, fmt.Errorf("frozen starter requires an array")
	}
	if len(rows) > MaxSeedFiles {
		return nil, fmt.Errorf("frozen starter exceeds %d files", MaxSeedFiles)
	}
	files := make([]book.SeedFile, len(rows))
	seen := map[string]bool{}
	for i, row := range rows {
		if !fs.ValidPath(row.Path) || !book.IsSyncable(row.Path) || seen[row.Path] || book.HashRawBytes(row.Content) != row.SHA256 {
			return nil, fmt.Errorf("invalid or changed frozen starter file %q", row.Path)
		}
		seen[row.Path] = true
		files[i] = book.SeedFile{Path: row.Path, Content: row.Content}
	}
	return files, nil
}
