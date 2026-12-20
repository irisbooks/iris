package mcpregister

import (
	jsonv2 "encoding/json/v2"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func readConfig(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var m map[string]any
	if err := jsonv2.Unmarshal(data, &m); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return m
}

func TestRegistered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cfg.json")

	// Missing file → not registered, no error.
	if ok, err := Registered(path, "mcpServers", ServerName); err != nil || ok {
		t.Errorf("missing file: ok=%v err=%v; want false, nil", ok, err)
	}

	if err := os.WriteFile(path, []byte(`{"mcpServers":{"irisbooks":{"command":"/iris","args":["mcp","serve","--book-path","/b"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, err := Registered(path, "mcpServers", ServerName); err != nil || !ok {
		t.Fatalf("ok=%v err=%v; want true, nil", ok, err)
	}

	// Wrong key → not registered.
	if ok, _ := Registered(path, "servers", ServerName); ok {
		t.Error("found entry under wrong serversKey")
	}

	// Corrupt file → error, not a silent "not registered".
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Registered(path, "mcpServers", ServerName); err == nil {
		t.Error("expected error on corrupt config, got nil")
	}
}

func TestRemoveFromFile_PreservesSiblings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cfg.json")
	if err := os.WriteFile(path, []byte(`{"mcpServers":{"other":{"command":"x"},"irisbooks":{"command":"/iris"}},"theme":"dark"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	removed, err := RemoveFromFile(path, "mcpServers", ServerName)
	if err != nil || !removed {
		t.Fatalf("removed=%v err=%v; want true, nil", removed, err)
	}
	m := readConfig(t, path)
	if m["theme"] != "dark" {
		t.Errorf("theme key lost: %v", m["theme"])
	}
	servers := m["mcpServers"].(map[string]any)
	if _, ok := servers["other"]; !ok {
		t.Errorf("sibling server lost: %v", servers)
	}
	if _, ok := servers[ServerName]; ok {
		t.Errorf("entry still present: %v", servers)
	}
}

func TestRemoveFromFile_DeletesEmptiedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cfg.json")
	if err := os.WriteFile(path, []byte(`{"mcpServers":{"irisbooks":{"command":"/iris"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	removed, err := RemoveFromFile(path, "mcpServers", ServerName)
	if err != nil || !removed {
		t.Fatalf("removed=%v err=%v; want true, nil", removed, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("file emptied by removal should be deleted (err=%v)", err)
	}
}

func TestRemoveFromFile_NoOpWhenAbsent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cfg.json")
	// Missing file.
	if removed, err := RemoveFromFile(path, "mcpServers", ServerName); err != nil || removed {
		t.Errorf("missing file: removed=%v err=%v; want false, nil", removed, err)
	}
	// File without our entry — must survive untouched.
	if err := os.WriteFile(path, []byte(`{"mcpServers":{"other":{"command":"x"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if removed, err := RemoveFromFile(path, "mcpServers", ServerName); err != nil || removed {
		t.Errorf("absent entry: removed=%v err=%v; want false, nil", removed, err)
	}
	if _, ok := readConfig(t, path)["mcpServers"].(map[string]any)["other"]; !ok {
		t.Error("no-op removal disturbed the file")
	}
}

// writeCodexStub writes a fake codex whose `mcp list` prints listOutput and
// which appends every invocation to the returned log path.
func writeCodexStub(t *testing.T, listOutput string) (logPath string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("stub codex is a POSIX shell script")
	}
	dir := t.TempDir()
	logPath = filepath.Join(dir, "calls.log")
	stub := filepath.Join(dir, "codex")
	script := "#!/bin/sh\necho \"$@\" >> " + logPath + "\nif [ \"$2\" = list ]; then echo '" + listOutput + "'; fi\n"
	if err := os.WriteFile(stub, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("IRISBOOKS_CODEX_BIN", stub)
	return logPath
}

func TestCodexRegistered(t *testing.T) {
	t.Run("absent codex", func(t *testing.T) {
		t.Setenv("IRISBOOKS_CODEX_BIN", "")
		if registered, err := CodexRegistered(); err != nil || registered {
			t.Errorf("registered=%v err=%v; want false, nil", registered, err)
		}
	})
	t.Run("listed", func(t *testing.T) {
		writeCodexStub(t, ServerName+"  /iris mcp serve")
		if registered, err := CodexRegistered(); err != nil || !registered {
			t.Errorf("registered=%v err=%v; want true, nil", registered, err)
		}
	})
	t.Run("not listed", func(t *testing.T) {
		writeCodexStub(t, "other  /x")
		if registered, err := CodexRegistered(); err != nil || registered {
			t.Errorf("registered=%v err=%v; want false, nil", registered, err)
		}
	})
}

func TestUnregisterCodex(t *testing.T) {
	t.Run("removes when registered", func(t *testing.T) {
		logPath := writeCodexStub(t, ServerName)
		removed, err := UnregisterCodex()
		if err != nil || !removed {
			t.Fatalf("removed=%v err=%v; want true, nil", removed, err)
		}
		data, _ := os.ReadFile(logPath)
		if !strings.Contains(string(data), "mcp remove "+ServerName) {
			t.Errorf("codex mcp remove not invoked; calls:\n%s", data)
		}
	})
	t.Run("no-op when not registered", func(t *testing.T) {
		logPath := writeCodexStub(t, "")
		removed, err := UnregisterCodex()
		if err != nil || removed {
			t.Fatalf("removed=%v err=%v; want false, nil", removed, err)
		}
		data, _ := os.ReadFile(logPath)
		if strings.Contains(string(data), "mcp remove") {
			t.Errorf("remove invoked despite absent entry; calls:\n%s", data)
		}
	})
	t.Run("no-op when codex absent", func(t *testing.T) {
		t.Setenv("IRISBOOKS_CODEX_BIN", "")
		if removed, err := UnregisterCodex(); err != nil || removed {
			t.Errorf("removed=%v err=%v; want false, nil", removed, err)
		}
	})
}

func TestClaudeDesktopConfigPath_HonorsOverride(t *testing.T) {
	t.Setenv("IRISBOOKS_CLAUDE_CONFIG", "/tmp/custom/cfg.json")
	p, err := ClaudeDesktopConfigPath()
	if err != nil {
		t.Fatalf("path: %v", err)
	}
	if p != "/tmp/custom/cfg.json" {
		t.Errorf("path = %q; want override", p)
	}
}
