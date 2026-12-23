// Package pricestore stores user-scoped prices in calendar-year JSONL files.
// Confirmed server facts and pending local edits are distinct; timestamps are
// provenance, never conflict-resolution clocks. Price files stay outside books.
package pricestore

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/irisbooks/iris/clock"
	"github.com/irisbooks/iris/internal/bykey"
	"github.com/irisbooks/iris/internal/filelock"
	"github.com/irisbooks/iris/internal/userconfig"
	"github.com/irisbooks/iris/jsonx"
	"github.com/irisbooks/iris/money"
)

const (
	fileName = "prices.jsonl"
	fileMode = 0o600
	dirMode  = 0o700
)
const (
	OriginLocal   = "local"
	OriginServer  = "server"
	originDiscard = "discard"
)

type Observation struct {
	Unit         string        `json:"unit"`
	Currency     string        `json:"currency"`
	Date         string        `json:"date"`
	Price        money.Decimal `json:"price"`
	Source       string        `json:"source,omitempty"`
	Origin       string        `json:"origin"`
	RecordedAt   time.Time     `json:"recordedAt"`
	RecordedBy   string        `json:"recordedBy,omitempty"`
	Revision     int64         `json:"revision,omitzero"`
	BaseRevision int64         `json:"baseRevision,omitzero"`
	EditID       string        `json:"editId,omitempty"`
	ParentEditID string        `json:"parentEditId,omitempty"`
	AckEditID    string        `json:"ackEditId,omitempty"`
	Legacy       bool          `json:"legacy,omitzero"`
}

func (o Observation) key() string { return o.Unit + "\x00" + o.Currency + "\x00" + o.Date }
func same(a, b Observation) bool  { return a.Price == b.Price && a.Source == b.Source }

// CloudPlaces is how many decimal places the cloud's price table keeps. A price
// with more stays in this log.
const CloudPlaces = 6

type Conflict struct {
	Local  Observation `json:"local"`
	Server Observation `json:"server"`
}

// FolderDir holds a parent folder's own settings and prices. It mirrors the user
// level directory, so the same files mean the same thing at either level.
const FolderDir = ".irisbooks"

// Store paths point at the yearly directory, with the legacy file alongside it.
type Store struct {
	path, legacy string
	// folder is the parent folder whose store this is, "" for the user's own.
	folder string
}

func Open() (*Store, error) {
	dir, err := userconfig.Dir()
	if err != nil {
		return nil, err
	}
	return OpenAt(filepath.Join(dir, fileName)), nil
}
func OpenAt(path string) *Store {
	if strings.HasSuffix(path, ".jsonl") {
		return &Store{path: strings.TrimSuffix(path, ".jsonl"), legacy: path}
	}
	return &Store{path: path, legacy: path + ".jsonl"}
}
func (s *Store) Path() string { return s.path }

// OpenFolder is a parent folder's own price log. It travels with the folder and
// never syncs: the server's price table is per user.
func OpenFolder(parent string) *Store {
	s := OpenAt(filepath.Join(parent, FolderDir, "prices"))
	s.folder = parent
	return s
}

// checkFolder refuses a link anywhere in a parent folder's store. The folder
// may be shared, and whoever put a link there would choose which file iris
// writes, or copies into the folder: the user's own price log, say. The
// user's own store may be linked as they like.
func (s *Store) checkFolder() error {
	if s.folder == "" {
		return nil
	}
	check := func(path string, dir bool) error {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if dir && !info.IsDir() {
			return fmt.Errorf("%s must be a real folder, not a link or a file", path)
		}
		if !dir && !info.Mode().IsRegular() {
			return fmt.Errorf("%s must be a regular file, not a link", path)
		}
		return nil
	}
	for _, dir := range []string{filepath.Join(s.folder, FolderDir), s.path} {
		if err := check(dir, true); err != nil {
			return err
		}
	}
	files, err := s.Files()
	if err != nil {
		return err
	}
	for _, file := range files {
		if err := check(file, false); err != nil {
			return err
		}
	}
	return nil
}

// Exists says whether the log has been started.
func (s *Store) Exists() bool {
	_, err := os.Stat(s.path)
	return err == nil
}

// Layer puts a folder's prices over the user's, one series at a time. A folder
// that prices a unit owns that unit: a newer personal price mustn't leak into a
// client's valuation. Units it doesn't price fall through to the user's log.
func Layer(folder, user []Observation) []Observation {
	series := func(o Observation) string { return o.Unit + "\x00" + o.Currency }
	owned := map[string]bool{}
	out := append([]Observation{}, folder...)
	for _, o := range folder {
		owned[series(o)] = true
	}
	for _, o := range user {
		if !owned[series(o)] {
			out = append(out, o)
		}
	}
	sortObservations(out)
	return out
}

// reading runs fn while no one writes the log, and creates nothing: the folder
// shouldn't change because someone looked at it. fn gets the events of each
// year (or of one, when year isn't 0) in turn, oldest year first.
func (s *Store) reading(year int, fn func(log []Observation)) error {
	if err := s.checkFolder(); err != nil {
		return err
	}
	run := func() error {
		if _, err := os.Stat(s.path); errors.Is(err, os.ErrNotExist) {
			// Not split into years yet, which the next write does.
			return s.readLegacy(year, fn)
		}
		paths, err := s.years()
		if err != nil {
			return err
		}
		for _, path := range paths {
			if year != 0 && filepath.Base(path) != yearFile(year) {
				continue
			}
			log, err := readLog(path)
			if err != nil {
				return err
			}
			fn(log)
		}
		return nil
	}
	unlock, err := filelock.RLock(context.Background(), s.path+".lock")
	if errors.Is(err, os.ErrNotExist) {
		return run() // nothing has ever written here
	}
	if err != nil {
		return err
	}
	defer unlock()
	return run()
}

func (s *Store) readLegacy(year int, fn func(log []Observation)) error {
	groups, err := s.legacyYears()
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(groups)) {
		if year == 0 || name == yearFile(year) {
			fn(groups[name])
		}
	}
	return nil
}

// locked runs fn as the only one using the log.
func (s *Store) locked(fn func() error) error {
	if err := s.checkFolder(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), dirMode); err != nil {
		return err
	}
	unlock, err := filelock.Lock(context.Background(), s.path+".lock")
	if err != nil {
		return err
	}
	defer unlock()
	if err := s.migrate(); err != nil {
		return err
	}
	return fn()
}

// A separate pass lock serializes syncs while allowing local captures during HTTP calls.
func (s *Store) LockSync(ctx context.Context) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(s.path), dirMode); err != nil {
		return nil, err
	}
	return filelock.Lock(ctx, s.path+".sync.lock")
}
func yearPath(root, date string) (string, error) {
	d, err := time.Parse("2006-01-02", date)
	if err != nil || d.Year() < 1 {
		return "", fmt.Errorf("invalid price date %q", date)
	}
	return filepath.Join(root, yearFile(d.Year())), nil
}

func yearFile(year int) string { return fmt.Sprintf("%04d.jsonl", year) }

// logLine is an Observation as a log holds it. Logs written before prices were
// decimal text hold millionths of the currency in valueMicro instead.
type logLine struct {
	Observation
	ValueMicro int64 `json:"valueMicro,omitzero"`
}

// readLog reads a log's events. A last line cut short is a write that never
// finished, so it is no event; the next write clears it (openLog).
func readLog(path string) ([]Observation, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := []Observation{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for line := 1; sc.Scan(); line++ {
		raw := strings.TrimSpace(sc.Text())
		if raw == "" {
			continue
		}
		var l logLine
		if err := jsonv2.Unmarshal([]byte(raw), &l); err != nil {
			if cutShort(err) && !sc.Scan() && sc.Err() == nil {
				if ended, endErr := endsLine(f); endErr != nil {
					return nil, endErr
				} else if !ended {
					break
				}
			}
			return nil, fmt.Errorf("pricestore: %s line %d: %w", path, line, err)
		}
		o := l.Observation
		if o.Price.IsZero() {
			o.Price = money.NewDecimal(l.ValueMicro, 6)
		}
		if _, err := yearPath(filepath.Dir(path), o.Date); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, sc.Err()
}

// cutShort reports whether a line failed to decode because it stops midway,
// as opposed to holding something else.
func cutShort(err error) bool { return errors.Is(err, io.ErrUnexpectedEOF) }

// endsLine reports whether f is empty or its last line is terminated.
func endsLine(f *os.File) (bool, error) {
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return err == nil, err
	}
	last := make([]byte, 1)
	_, err = f.ReadAt(last, info.Size()-1)
	return last[0] == '\n', err
}

// openLog opens a log to append to, at the start of a line: what a write that
// never finished left at the end is removed, and a whole last line that lacks
// its newline gets one. The caller holds the store's lock.
func openLog(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_RDWR, fileMode)
	if err != nil {
		return nil, err
	}
	if err := mendEnd(f); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func mendEnd(f *os.File) error {
	if ended, err := endsLine(f); ended || err != nil {
		return err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	start := bytes.LastIndexByte(data, '\n') + 1
	if last := bytes.TrimSpace(data[start:]); len(last) > 0 && cutShort(jsonv2.Unmarshal(last, new(logLine))) {
		// By name: Windows gives a file opened to append no right to truncate.
		return os.Truncate(f.Name(), int64(start))
	}
	_, err = f.Write([]byte{'\n'})
	return err
}

func validateObservation(o Observation) error {
	if strings.TrimSpace(o.Unit) == "" || strings.TrimSpace(o.Currency) == "" || o.Price.Sign() <= 0 || o.Revision < 0 || o.BaseRevision < 0 {
		return errors.New("pricestore: unit, currency, positive price and non-negative revisions required")
	}
	_, err := yearPath("", o.Date)
	return err
}

func appendLog(path string, o Observation) error {
	b, err := jsonx.Marshal(o)
	if err != nil {
		return err
	}
	f, err := openLog(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		_ = f.Truncate(info.Size())
		return err
	}
	return f.Sync()
}

// Migration writes into a temporary directory and publishes it once. A crash
// before rename leaves the original authoritative; the legacy file is retained.
func (s *Store) migrate() error {
	if _, err := os.Stat(s.path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := os.Stat(s.legacy); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	groups, err := s.legacyYears()
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(s.path), ".prices-migrate-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	for name, rows := range bykey.All(groups) {
		if err := appendMany(filepath.Join(tmp, name), rows); err != nil {
			return err
		}
	}
	return os.Rename(tmp, s.path)
}

// legacyYears is the legacy file as yearly logs, by file name; none without
// one. The same file always gives the same edit IDs, so a choice made on what
// a read showed still holds once a write has split the file.
func (s *Store) legacyYears() (map[string][]Observation, error) {
	obs, err := readLog(s.legacy)
	if err != nil {
		return nil, err
	}
	// Preserve the old timestamp fold, then use append order for new captures.
	sort.SliceStable(obs, func(i, j int) bool { return obs[i].RecordedAt.Before(obs[j].RecordedAt) })
	groups := map[string][]Observation{}
	for i, o := range obs {
		if o.Origin != OriginServer {
			o.Origin, o.Legacy = OriginLocal, true
			b, err := jsonx.Marshal(o)
			if err != nil {
				return nil, err
			}
			sum := sha256.Sum256(append(b, []byte(fmt.Sprint(i))...))
			o.EditID = hex.EncodeToString(sum[:])
		}
		name, err := yearPath("", o.Date)
		if err != nil {
			return nil, err
		}
		groups[name] = append(groups[name], o)
	}
	return groups, nil
}
func (s *Store) years() ([]string, error) {
	entries, err := os.ReadDir(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, e := range entries {
		name := e.Name()
		if len(name) == 10 && strings.HasSuffix(name, ".jsonl") && !e.IsDir() {
			if _, err := time.Parse("2006", name[:4]); err != nil {
				continue
			}
			out = append(out, filepath.Join(s.path, name))
		}
	}
	sort.Strings(out)
	return out, nil
}
func newEditID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(id[:]), nil
}

func (s *Store) Append(o Observation) error {
	return s.locked(func() error {
		if err := validateObservation(o); err != nil {
			return err
		}
		path, err := yearPath(s.path, o.Date)
		if err != nil {
			return err
		}
		if o.RecordedAt.IsZero() {
			o.RecordedAt = clock.Now()
		}
		if o.Origin == "" {
			o.Origin = OriginLocal
		}
		if o.Origin == OriginLocal {
			log, err := readLog(path)
			if err != nil {
				return err
			}
			c := foldCells(log)[o.key()]
			if c.pending != nil {
				o.BaseRevision, o.Legacy, o.ParentEditID = c.pending.BaseRevision, c.pending.Legacy, c.pending.EditID
			} else if c.confirmed != nil {
				o.BaseRevision = c.confirmed.Revision
			}
			o.EditID, err = newEditID()
			if err != nil {
				return err
			}
		}
		return appendLog(path, o)
	})
}
func (s *Store) Load() ([]Observation, error) {
	var out []Observation
	err := s.reading(0, func(log []Observation) { out = append(out, log...) })
	return out, err
}

// Fold returns effective facts; a conflicted pending edit uses the confirmed fact.
func Fold(obs []Observation) map[string]Observation {
	out := map[string]Observation{}
	for k, c := range foldCells(obs) {
		if o := c.effective(); o != nil {
			out[k] = *o
		}
	}
	return out
}
func sortObservations(out []Observation) {
	sort.Slice(out, func(i, j int) bool { return out[i].key() < out[j].key() })
}

// Read one year at a time, discarding raw events before moving to the next.
func (s *Store) view(wantEffective, wantPending, wantConflicts bool, year int) (effective, pending []Observation, conflicts []Conflict, err error) {
	err = s.reading(year, func(log []Observation) {
		for _, c := range foldCells(log) {
			if o := c.effective(); wantEffective && o != nil {
				effective = append(effective, *o)
			}
			if wantPending && c.pending != nil {
				pending = append(pending, *c.pending)
			}
			if wantConflicts && c.conflicted() {
				conflicts = append(conflicts, Conflict{Local: *c.pending, Server: *c.confirmed})
			}
		}
	})
	sortObservations(effective)
	sortObservations(pending)
	sort.Slice(conflicts, func(i, j int) bool { return conflicts[i].Local.key() < conflicts[j].Local.key() })
	return
}
func (s *Store) Latest() ([]Observation, error) {
	out, _, _, err := s.view(true, false, false, 0)
	return out, err
}
func (s *Store) Pending() ([]Observation, error) {
	_, out, _, err := s.view(false, true, false, 0)
	return out, err
}
func (s *Store) Conflicts() ([]Conflict, error) {
	_, _, out, err := s.view(false, false, true, 0)
	return out, err
}

// ErrConflictChanged is a choice made on a conflict that has since changed:
// resolved elsewhere, edited again here, or changed again in the cloud.
var ErrConflictChanged = errors.New("price conflict changed; list conflicts again")

// Resolve guards the displayed local edit and server revision against changes
// while the user decides. Keeping local creates a new edit against that revision.
func (s *Store) Resolve(unit, currency, date, choice string, revision int64, editID string) error {
	return s.ResolveAll([]Resolution{{Unit: unit, Currency: currency, Date: date, Choice: choice, Revision: revision, EditID: editID}})
}

// Resolution is one choice on a listed conflict: "local" or "server", with the
// server revision and local edit ID that were shown.
type Resolution struct {
	Unit, Currency, Date string
	Choice               string
	Revision             int64
	EditID               string
}

// ResolveAll makes every choice or none. A choice on a conflict that changed,
// or one named twice, refuses them all, so a choice made for many prices never
// lands on some of them.
func (s *Store) ResolveAll(choices []Resolution) error {
	return s.locked(func() error {
		type write struct {
			path string
			o    Observation
		}
		cells := map[string]map[string]cell{}
		chosen := map[string]bool{}
		writes := make([]write, 0, len(choices))
		for _, r := range choices {
			path, err := yearPath(s.path, r.Date)
			if err != nil {
				return err
			}
			if cells[path] == nil {
				log, err := readLog(path)
				if err != nil {
					return err
				}
				cells[path] = foldCells(log)
			}
			key := (Observation{Unit: r.Unit, Currency: r.Currency, Date: r.Date}).key()
			c := cells[path][key]
			if chosen[key] || !c.conflicted() || c.confirmed.Revision != r.Revision || c.pending.EditID != r.EditID {
				return ErrConflictChanged
			}
			chosen[key] = true
			o := *c.pending
			switch r.Choice {
			case "server":
				o.Origin, o.AckEditID = originDiscard, o.EditID
			case "local":
				o.BaseRevision, o.Legacy, o.RecordedAt = r.Revision, false, clock.Now()
				o.EditID, err = newEditID()
				if err != nil {
					return err
				}
			default:
				return errors.New("choose local or server")
			}
			writes = append(writes, write{path, o})
		}
		for _, w := range writes {
			if err := appendLog(w.path, w.o); err != nil {
				return err
			}
		}
		return nil
	})
}

// ReportPrices captures effective prices and conflicts under one read lock.
func (s *Store) ReportPrices() ([]Observation, []Conflict, error) {
	effective, _, conflicts, err := s.view(true, false, true, 0)
	return effective, conflicts, err
}

// Files inventories only owned files without migrating or creating anything.
// Uninstall dry runs must leave the legacy log and unknown neighbours untouched.
func (s *Store) Files() ([]string, error) {
	out := []string{s.legacy, s.path + ".lock", s.path + ".sync.lock", filepath.Join(s.path, "sync-state.json")}
	years, err := s.years()
	if err != nil {
		return nil, err
	}
	return append(out, years...), nil
}

func (s *Store) ReportPricesYear(year int) ([]Observation, []Conflict, error) {
	if year < 0 || year > 9999 {
		return nil, nil, errors.New("year must be 1–9999")
	}
	effective, _, conflicts, err := s.view(true, false, true, year)
	return effective, conflicts, err
}
func (s *Store) syncEdits() ([]Observation, []Conflict, error) {
	_, pending, conflicts, err := s.view(false, true, true, 0)
	return pending, conflicts, err
}
