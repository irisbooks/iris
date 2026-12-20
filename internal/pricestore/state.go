package pricestore

import (
	jsonv2 "encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/irisbooks/iris/jsonx"
)

// ErrOtherAccount is a sync under a credential for an endpoint or user other
// than the one this log first synced with. The server's price table is per user,
// so one log can't follow two.
var ErrOtherAccount = errors.New("price store belongs to a different endpoint or user; use a separate IRISBOOKS_TOKEN_FILE directory")

type SyncState struct {
	Endpoint     string `json:"endpoint"`
	UserID       string `json:"userId"`
	Cursor       string `json:"cursor"`
	Bootstrapped bool   `json:"bootstrapped"`
}

func (s *Store) readState() (SyncState, error) {
	b, err := os.ReadFile(filepath.Join(s.path, "sync-state.json"))
	if errors.Is(err, os.ErrNotExist) {
		return SyncState{}, nil
	}
	if err != nil {
		return SyncState{}, err
	}
	var state SyncState
	err = jsonv2.Unmarshal(b, &state)
	return state, err
}
func (s *Store) saveState(state SyncState) error {
	if err := os.MkdirAll(s.path, dirMode); err != nil {
		return err
	}
	b, err := jsonx.Marshal(state)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(s.path, ".state-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(s.path, "sync-state.json"))
}
func (s *Store) State() (SyncState, error) {
	var state SyncState
	err := s.locked(func() error { var err error; state, err = s.readState(); return err })
	return state, err
}
func (s *Store) Bind(endpoint, user string) error {
	return s.locked(func() error {
		endpoint = strings.TrimRight(endpoint, "/")
		if endpoint == "" || user == "" {
			return errors.New("price sync identity missing")
		}
		state, err := s.readState()
		if err != nil {
			return err
		}
		if state.Endpoint != "" && (state.Endpoint != endpoint || state.UserID != user) {
			return ErrOtherAccount
		}
		if state.Endpoint == "" {
			state.Endpoint, state.UserID = endpoint, user
			return s.saveState(state)
		}
		return nil
	})
}

// Apply persists every remote fact before publishing the page checkpoint.
// Replayed pages skip already-known facts. Acknowledgements are durable log
// events scoped to one local edit ID, rather than clearing a whole price cell.
func (s *Store) Apply(rows []Observation, cursor string) error {
	_, err := s.apply(rows, cursor)
	return err
}

// apply is Apply, counting the facts that were new here.
func (s *Store) apply(rows []Observation, cursor string) (int, error) {
	added := 0
	err := s.locked(func() error {
		groups := map[string][]Observation{}
		for _, o := range rows {
			if err := validateObservation(o); err != nil {
				return err
			}
			o.Origin = OriginServer
			path, err := yearPath(s.path, o.Date)
			if err != nil {
				return err
			}
			groups[path] = append(groups[path], o)
		}
		for path, rows := range groups {
			log, err := readLog(path)
			if err != nil {
				return err
			}
			cells := foldCells(log)
			filtered := []Observation{}
			for _, o := range rows {
				c := cells[o.key()]
				if o.AckEditID == "" && c.confirmed != nil && c.confirmed.Revision >= o.Revision {
					continue
				}
				filtered = append(filtered, o)
				copy := o
				c.confirmed = &copy
				cells[o.key()] = c
			}
			if err := appendMany(path, filtered); err != nil {
				return err
			}
			added += len(filtered)
		}
		if cursor != "" {
			state, err := s.readState()
			if err != nil {
				return err
			}
			if state.UserID == "" {
				return errors.New("cannot checkpoint unbound prices")
			}
			state.Cursor, state.Bootstrapped = cursor, true
			return s.saveState(state)
		}
		return nil
	})
	return added, err
}
func appendMany(path string, rows []Observation) error {
	if len(rows) == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, fileMode)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	for _, o := range rows {
		if err := jsonx.Write(f, o); err != nil {
			_ = f.Truncate(info.Size())
			return err
		}
	}
	return f.Sync()
}
