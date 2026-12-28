package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/festival-season-indent-planner/internal/indent"
)

// Store keeps the plan in memory and on disk in one plain JSON file. Writes
// go to a temporary file beside it and are renamed over the old one, so a
// crash or a full disk leaves the previous good file in place.
type Store struct {
	mu   sync.RWMutex
	path string
	plan *indent.Plan
}

// OpenStore loads the data file, or starts an empty plan if there is none.
// It creates nothing until something is saved. An empty, cut-off or
// unreadable file is refused rather than opened as a new plan, which would
// hide the loss.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, plan: indent.NewPlan()}
	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("the data file %s is empty: put your backup copy in its place, or delete the file to start a new plan", absolute)
	}
	loaded := indent.NewPlan()
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s cannot be read (%v): put your backup copy in its place, or move the file aside to start a new plan", absolute, err)
	}
	loaded.Normalise()
	if err := loaded.Check(); err != nil {
		return nil, fmt.Errorf("the data file %s holds a figure the tool cannot use (%v): correct it, put your backup copy in its place, or move the file aside to start a new plan", absolute, err)
	}
	s.plan = loaded
	return s, nil
}

// Path is where the data file lives.
func (s *Store) Path() string { return s.path }

// Read runs fn against the plan under a read lock. fn must not keep it.
func (s *Store) Read(fn func(p *indent.Plan)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.plan)
}

// Write runs fn against a copy of the plan, saves the copy, and only then
// makes it the plan. If fn or the save fails, memory and disk are unchanged.
func (s *Store) Write(fn func(p *indent.Plan) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(s.plan)
	if err != nil {
		return fmt.Errorf("could not copy the plan: %w", err)
	}
	next := indent.NewPlan()
	if err := json.Unmarshal(raw, next); err != nil {
		return fmt.Errorf("could not copy the plan: %w", err)
	}
	next.Normalise()
	if err := fn(next); err != nil {
		return err
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.plan = next
	return nil
}

func (s *Store) save(plan *indent.Plan) error {
	raw, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the plan: %w", err)
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened
	// Costs and stock are the owner's business figures: readable by them only.
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
