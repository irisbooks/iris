package book

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Standard subdirectories within a book.
const (
	DirConfig   = "config"
	DirRaw      = "raw"
	DirJournals = "journals"
	DirAssets   = "assets"
	DirSeals    = "seals"
	DirNotes    = "notes"
	DirCompiled = "compiled"

	// DirOverlays is the book layer of the region overlay
	// (config/overlays/*.yaml): rules, recipes and derivations the book
	// adds on top of the published overlay it pins. Synced and sealed
	// like the rest of config/; created only when someone writes the
	// first file — never reserved empty (see AllStandardDirs).
	DirOverlays = DirConfig + "/overlays"
	// DirOverlayPackages carries immutable policy snapshots, including inactive
	// and historical versions. It is authoritative Book content, never a cache.
	DirOverlayPackages = DirConfig + "/overlay-packages"
	// DirIris is per-machine runtime state (sync queue and snapshot, local
	// id, overlay trust). Not in AllStandardDirs — created on demand by the
	// component that needs it, always through EnsureRuntimeDir (or
	// LockSync), which also keeps it out of git.
	DirIris = ".iris"
)

// The package store, DirOverlays and DirOverlayPackages together: the book's
// own layer and every package copy it keeps, active or retained. Each limit
// holds for the store as a whole, so a write that would cross one is refused
// before any file of it lands.
const (
	MaxPackageStoreFiles     = 1024
	MaxPackageStoreBytes     = 64 << 20
	MaxPackageStoreFileBytes = 4 << 20
)

// Standard file names within a book.
const (
	FileBook      = "config/book.yaml"
	FileChart     = "config/chart-of-accounts.yaml"
	FileRules     = "config/rules.yaml"
	FileClaude    = "CLAUDE.md"
	FileAgents    = "AGENTS.md"
	FileLLMGuide  = "LLM-GUIDE.md" // Legacy guide, preserved when upgrading older books.
	FileTodos     = "notes/todos.md"
	FileQuestions = "notes/open-questions.md"
	FileDecisions = "notes/decisions.md"
	FileWorkflow  = "notes/workflow.md"
)

// Layout describes a book's folder paths.
type Layout struct {
	Root string
}

// NewLayout returns a Layout for the book rooted at path.
func NewLayout(path string) Layout {
	return Layout{Root: path}
}

// Abs returns the absolute path of a subpath within the book.
func (l Layout) Abs(rel string) string {
	return filepath.Join(l.Root, rel)
}

// Config returns the path to the config directory.
func (l Layout) Config() string { return l.Abs(DirConfig) }

// Raw returns the path to the raw directory.
func (l Layout) Raw() string { return l.Abs(DirRaw) }

// Journals returns the path to the journals directory.
func (l Layout) Journals() string { return l.Abs(DirJournals) }

// Assets returns the path to the assets directory.
func (l Layout) Assets() string { return l.Abs(DirAssets) }

// Seals returns the path to the seals directory.
func (l Layout) Seals() string { return l.Abs(DirSeals) }

// Notes returns the path to the notes directory.
func (l Layout) Notes() string { return l.Abs(DirNotes) }

// Compiled returns the path to the compiled directory.
func (l Layout) Compiled() string { return l.Abs(DirCompiled) }

// Filings returns the absolute path to filings/ (recorded return
// artifacts — see Filing). Created on demand, like .iris/.
func (l Layout) Filings() string { return l.Abs(DirFilings) }

// BookFile returns the path to config/book.yaml.
func (l Layout) BookFile() string { return l.Abs(FileBook) }

// ChartFile returns the path to config/chart-of-accounts.yaml.
func (l Layout) ChartFile() string { return l.Abs(FileChart) }

// RulesFile returns the path to config/rules.yaml.
func (l Layout) RulesFile() string { return l.Abs(FileRules) }

// SyncRoots returns where every syncable file lives: the root AGENTS.md
// (a file) and the subtrees IsSyncable admits files from. IsSyncable
// decides file by file; these are only where a walk starts. The sync
// walker, `iris diff`'s walker and FindConflictSidecars all start here,
// so a root added once reaches all three — a root one of them missed
// made its files phantom deletions, or its conflicts invisible.
func (l Layout) SyncRoots() []string {
	return []string{
		l.Abs(FileAgents),
		l.Journals(),
		l.Notes(),
		l.Config(),
		l.Raw(),
		l.Assets(),
		l.Filings(),
	}
}

// IsBook reports whether path appears to be an IrisBooks book
// (has config/book.yaml).
func IsBook(path string) bool {
	_, err := os.Stat(filepath.Join(path, FileBook))
	return err == nil
}

// FindBookRoot walks up from start looking for the nearest directory that
// is a book (contains config/book.yaml). Empty start means current working
// directory. Returns the absolute path of the book root, or an error if no
// ancestor is a book.
//
// Used by the CLI to support running file-mode commands without an explicit
// path argument when the user is already inside a book tree — same UX as
// git/npm/cargo. The walk stops at the filesystem root; symlinks are
// followed by virtue of using the OS-resolved cwd.
func FindBookRoot(start string) (string, error) {
	if start == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		start = wd
	}
	abs, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	dir := abs
	for {
		if IsBook(dir) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", &NotInBookError{Start: abs}
		}
		dir = parent
	}
}

// NotInBookError is returned by FindBookRoot when no ancestor of the
// starting directory is a book. The Start field is the absolute path the
// search began from; callers use it to compose a helpful message.
type NotInBookError struct {
	Start string
}

func (e *NotInBookError) Error() string {
	return "not inside an IrisBooks book (no config/book.yaml in " + e.Start + " or any parent)"
}

// IsSyncable reports whether the given book-relative, forward-slash
// path is one the sync layer cares about. The set must stay aligned
// with what a sync pass scans (syncclient's scanLocal) and what
// `iris diff` lists (loadLiveSyncableFiles), so both agree on "what
// counts as a book file."
//
// Currently: root AGENTS.md, journals/*.md, assets/*.md, notes/*.md, filings/*.md, the
// canonical config files (book/chart/rules/balance-assertions), config/overlays/*.yaml,
// the book layer's Markdown guides (config/overlays/guides/*.md), and
// every file under raw/ (any extension — raw is source documents,
// treated as opaque bytes by the server's validateRaw) — minus anything
// with a local-noise segment (IsLocalNoise). Shim files like CLAUDE.md and
// AI-tool forwards stay local to each machine and are never synced.
func IsSyncable(rel string) bool {
	// Conflict sidecars are local-only scratch (see ConflictSuffix). They
	// must never sync — including under raw/, where the extension filter
	// below would otherwise admit any file. This guard is what lets the
	// rest of the system (sync walkers, the .md file-mode walkers, the
	// server write-boundary) ignore them for free.
	if IsConflictSidecar(rel) {
		return false
	}
	// OS and editor residue, checked per segment so a noise directory
	// (__MACOSX/, .hidden/) excludes everything beneath it. raw/ has no
	// extension filter, so without this Finder's .DS_Store and Explorer's
	// Thumbs.db sync as source documents.
	for _, seg := range strings.Split(rel, "/") {
		if IsLocalNoise(seg) {
			return false
		}
	}
	// AI coding agents load these names as trusted project instructions
	// wherever they sit in the tree, so a collaborator's notes/CLAUDE.md
	// or an emailed raw/.../AGENTS.md would bypass the Owner-only root
	// AGENTS.md. Only that root file syncs.
	if rel != FileAgents && IsAgentInstructionFile(path.Base(rel)) {
		return false
	}
	switch {
	case strings.HasPrefix(rel, DirOverlayPackages+"/"):
		return true
	case rel == FileAgents:
		return true
	case strings.HasPrefix(rel, DirJournals+"/") && strings.HasSuffix(rel, ".md"):
		return true
	case strings.HasPrefix(rel, DirAssets+"/") && strings.HasSuffix(rel, ".md"):
		return true
	case strings.HasPrefix(rel, DirNotes+"/") && strings.HasSuffix(rel, ".md"):
		return true
	case strings.HasPrefix(rel, DirFilings+"/") && strings.HasSuffix(rel, ".md"):
		// Recorded return artifacts (figures + provenance). Sealed and
		// archived with the book, unlike compiled/. Both sync walkers
		// (syncclient scanLocal / loadLiveSyncableFiles) enumerate it.
		return true
	case strings.HasPrefix(rel, DirOverlays+"/") && strings.HasSuffix(rel, ".yaml"):
		// The book layer of the region overlay: config/ is already walked
		// recursively by both walkers, so no walker change is needed.
		return true
	case isBookLayerGuide(rel):
		return true
	case strings.HasPrefix(rel, DirRaw+"/"):
		// raw/ holds source documents (PDFs, CSVs, images, receipts).
		// The server treats them as opaque bytes, the
		// JournalSourceRef invariant expects them to exist server-side
		// to satisfy a journal's attachment ref, so the reconciler
		// MUST diff this subtree like the others. No extension filter
		// — raw is binary-friendly; OS residue is excluded above.
		return true
	case rel == FileBook || rel == FileChart || rel == FileRules || rel == FileBalanceAssertions || rel == FilePriorYear:
		return true
	}
	return false
}

// isBookLayerGuide reports whether rel is one of the book layer's Markdown
// guides, config/overlays/guides/<name>.md (no deeper): inert reference
// text that the cloud's stored context serves. The server's write boundary
// (validate.validateOverlayFile) admits exactly this set, so the two must
// change together.
func isBookLayerGuide(rel string) bool {
	name, ok := strings.CutPrefix(rel, DirOverlays+"/guides/")
	return ok && strings.HasSuffix(name, ".md") && !strings.Contains(name, "/")
}

// IsCanonicalSyncPath reports whether rel is a syncable book path in
// canonical form (no empty, "." or ".." segments, no trailing slash).
// The server accepts writes only to such paths, and clients land only
// such paths from the server, so a collaborator cannot plant files the
// sync layer never pushes (CLAUDE.md, .mcp.json, .git) or spell a
// policy path another way (config//overlays/x.yaml).
//
// Every segment must also be portable (IsPortableSegment): the server
// accepts writes from any member's machine and every other member lands
// them, so a name Windows cannot create (NUL, a:b.pdf) or silently
// rewrites (CLAUDE.md. becomes CLAUDE.md) must never enter the feed.
func IsCanonicalSyncPath(rel string) bool {
	if rel == "" || path.Clean(rel) != rel || !IsSyncable(rel) {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if !IsPortableSegment(seg) {
			return false
		}
	}
	return true
}

// IsPortableSegment reports whether one path segment names the same file
// on every OS a member may sync from. It refuses what Windows rejects or
// rewrites: a trailing '.' or ' ' (dropped when the file is created),
// the reserved device names (CON, PRN, AUX, NUL, COM1-9, LPT1-9, also
// with an extension or a trailing space), the characters <>:"|?* and
// control characters (C0, DEL, C1), which also keeps escape sequences
// out of every terminal that prints a synced path.
func IsPortableSegment(seg string) bool {
	if seg == "" || strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") {
		return false
	}
	for _, r := range seg {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) || strings.ContainsRune(`<>:"|?*`, r) {
			return false
		}
	}
	return !isReservedDeviceName(seg)
}

// isReservedDeviceName mirrors Windows' device-name rule (as Go's
// filepath.IsLocal applies it): the part before the first '.', with
// trailing spaces dropped, compared case-insensitively. Windows 10 still
// treats "NUL.txt" as the device, so any extension counts.
func isReservedDeviceName(seg string) bool {
	base, _, _ := strings.Cut(seg, ".")
	base = strings.ToUpper(strings.TrimRight(base, " "))
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if len(base) >= 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) {
		switch base[3:] {
		case "1", "2", "3", "4", "5", "6", "7", "8", "9", "\u00b9", "\u00b2", "\u00b3":
			return true
		}
	}
	return false
}

// IsAgentInstructionFile reports whether a file name is one an AI coding
// agent auto-loads as project instructions (Claude Code, Codex, Gemini
// CLI). Case-insensitive: macOS and Windows resolve claude.md to
// CLAUDE.md. Dot-prefixed tool configs (.cursorrules, .github/…) are
// already local noise. Compared in the form Windows creates: trailing
// dots and spaces dropped and any ":stream" suffix cut, so CLAUDE.md. and
// CLAUDE.md::$DATA match too.
func IsAgentInstructionFile(name string) bool {
	name, _, _ = strings.Cut(name, ":")
	_, ok := agentInstructionNames[strings.ToLower(strings.TrimRight(name, ". "))]
	return ok
}

var agentInstructionNames = map[string]struct{}{
	"claude.md":          {},
	"claude.local.md":    {},
	"agents.md":          {},
	"agents.override.md": {},
	"agent.md":           {},
	"gemini.md":          {},
}

// IsLocalNoise reports whether one path segment (a file or directory
// name) is operating-system or editor residue rather than book content:
// hidden entries (.DS_Store, AppleDouble ._x, atomic-write temps),
// Office owner files (~$x.xlsx, present while the document is open),
// and the Windows and macOS metadata that is not dot-prefixed. Windows
// names match case-insensitively; Explorer writes them either way.
func IsLocalNoise(name string) bool {
	if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~$") {
		return true
	}
	_, ok := localNoiseNames[strings.ToLower(name)]
	return ok
}

var localNoiseNames = map[string]struct{}{
	"thumbs.db":         {},
	"ehthumbs.db":       {},
	"ehthumbs_vista.db": {},
	"desktop.ini":       {},
	"$recycle.bin":      {},
	"__macosx":          {}, // left behind by extracting a zip made on a Mac
	"icon\r":            {}, // a custom Finder folder icon
}

// ConflictSuffix is appended to a file's path to set the local (losing)
// side of a write conflict aside as a non-syncable scratch sidecar:
// "journals/2026-05-01.md" -> "journals/2026-05-01.md.conflicted".
//
// Deliberately NOT ".md". IsSyncable, every file-mode ".md" walker
// (filepathWalkMD, used by balance/report/validate/search/show + the
// index builder), and the server's write-boundary all key on the ".md"
// suffix, so a ".conflicted" file is inert everywhere — it never syncs,
// never projects into DSQL, and is never parsed as a journal/note/asset.
// That makes "a conflict sidecar can't be mistaken for a real journal"
// a structural guarantee rather than a rule each walker must remember.
//
// The winning (server) version takes the canonical path; the LLM merges
// from the sidecar into it, then deletes the sidecar. `iris sync`
// hard-rejects while any sidecar exists, so a half-merged file can't be
// pushed and a sidecar can't itself re-conflict.
const ConflictSuffix = ".conflicted"

// IsConflictSidecar reports whether rel is a conflict sidecar.
func IsConflictSidecar(rel string) bool {
	return strings.HasSuffix(rel, ConflictSuffix)
}

// ConflictSidecarPath returns the sidecar path for a canonical book path.
func ConflictSidecarPath(rel string) string {
	return rel + ConflictSuffix
}

// FindConflictSidecars walks the sync roots under root and returns
// the book-relative (forward-slash) paths of every conflict sidecar found,
// sorted. Shared by the sync engine's pre-flight gate, `iris diff` and
// iris view so all agree on "what's unresolved". The sidecar file on disk is
// the single source of truth for an outstanding conflict; deleting it
// (after merging) is what marks the conflict resolved.
func FindConflictSidecars(root string) ([]string, error) {
	var out []string
	for _, dir := range NewLayout(root).SyncRoots() {
		// A file root (AGENTS.md) gets its sidecar beside it, outside the
		// walk below. The canonical file need not exist: a remote delete
		// of a locally edited file leaves only the sidecar.
		if fi, err := os.Lstat(dir + ConflictSuffix); err == nil && fi.Mode().IsRegular() {
			rel, rerr := filepath.Rel(root, dir+ConflictSuffix)
			if rerr != nil {
				return nil, rerr
			}
			out = append(out, filepath.ToSlash(rel))
		}
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, werr error) error {
			if werr != nil {
				if os.IsNotExist(werr) {
					return nil
				}
				return werr
			}
			if d.IsDir() {
				if path != dir && IsLocalNoise(d.Name()) {
					return fs.SkipDir
				}
				return nil
			}
			rel, rerr := filepath.Rel(root, path)
			if rerr != nil {
				return rerr
			}
			rel = filepath.ToSlash(rel)
			if IsConflictSidecar(rel) {
				out = append(out, rel)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(out)
	return out, nil
}

// IsBinaryPath reports whether a syncable path holds opaque binary bytes
// that must be hashed and stored verbatim, rather than canonicalized as
// text. Text files are normalized (see Canonicalize) so line endings and
// trailing whitespace don't shift their hash across OSes/editors; binary
// files (PDFs, images, generated reports) must never be rewritten.
//
// raw/ is always user source documents. compiled/ holds AI-derived
// reports that may be binary (PDF, xlsx) — only known text extensions
// there are treated as canonicalizable.
func IsBinaryPath(rel string) bool {
	if strings.HasPrefix(rel, DirOverlayPackages+"/") {
		return true
	}
	if strings.HasPrefix(rel, DirRaw+"/") {
		return true
	}
	if strings.HasPrefix(rel, DirCompiled+"/") {
		switch strings.ToLower(filepath.Ext(rel)) {
		case ".md", ".markdown", ".txt", ".csv", ".tsv", ".json", ".yaml", ".yml", ".html", ".svg":
			return false
		default:
			return true
		}
	}
	return false
}

// AllStandardDirs returns all standard subdirectory names. DirSeals is
// deliberately absent: period closes live server-side (DSQL seals rows);
// a local seals/ folder in older books is tolerated but never created.
func AllStandardDirs() []string {
	return []string{DirConfig, DirRaw, DirJournals, DirNotes, DirCompiled}
}

// EnsureStandardDirs creates all standard top-level subdirectories under
// root. Safe to call on an already-initialized book.
//
// No type-based subdirectories are created inside raw/ — users and agents
// organize raw content however they like (by date, vendor, or flat). The
// agent infers document type from content, not folder location.
func EnsureStandardDirs(root string) error {
	for _, d := range AllStandardDirs() {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			return err
		}
	}
	return nil
}
