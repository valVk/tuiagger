package storage

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	writers         = 4
	writesPerWriter = 15
)

// TestConcurrentProcessesLoseNothing starts this test binary several times,
// each changing the same collection.
func TestConcurrentProcessesLoseNothing(t *testing.T) {
	if dir := os.Getenv("TUIAGGER_TEST_WRITER_DIR"); dir != "" {
		writeRepeatedly(t, dir, os.Getenv("TUIAGGER_TEST_WRITER"))
		return
	}
	dir := t.TempDir()
	s, _ := NewStore(dir, dir)
	if err := s.AddEnvironment("dev"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range writers {
		wg.Go(func() {
			cmd := exec.Command(os.Args[0], "-test.run=^TestConcurrentProcessesLoseNothing$")
			cmd.Env = append(os.Environ(), "TUIAGGER_TEST_WRITER_DIR="+dir, fmt.Sprintf("TUIAGGER_TEST_WRITER=%d", i))
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("writer %d: %v\n%s", i, err, out)
			}
		})
	}
	wg.Wait()

	const want = writers * writesPerWriter
	if got := len(s.LoadSavedRequests().Requests); got != want {
		t.Errorf("%d of %d saved requests left", got, want)
	}
	if got := len(s.LoadSavedRequests().Collections); got != want {
		t.Errorf("%d of %d collections left", got, want)
	}
	if got := len(s.LoadEnvironments().Environments[0].Variables); got != want {
		t.Errorf("%d of %d variables left", got, want)
	}
	if got := len(s.LoadHistory().Entries); got != want {
		t.Errorf("%d of %d history entries left", got, want)
	}
}

func writeRepeatedly(t *testing.T, dir, writer string) {
	s, err := NewStore(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := range writesPerWriter {
		name := fmt.Sprintf("w%s_%d", writer, i)
		_, err := s.AddSavedRequest(SavedRequest{Name: name})
		if err := errors.Join(err, s.SetEnvironmentVariable("dev", name, "1"), s.AddHistory(HistoryEntry{URL: name}), importCollection(s, name)); err != nil {
			t.Fatal(err)
		}
	}
}

func importCollection(s *Store, name string) error {
	_, _, err := s.ImportCollection(name, "/specs/"+name, []byte("{}"))
	return err
}

func TestSaveFailsWhileLocked(t *testing.T) {
	defer func(d time.Duration) { lockTimeout = d }(lockTimeout)
	lockTimeout = 20 * time.Millisecond
	dir := t.TempDir()
	s, _ := NewStore(dir, dir)
	unlock, err := lockDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetCredential("a", "b"); err == nil || !strings.Contains(err.Error(), "not saved") {
		t.Errorf("got %v", err)
	}
	unlock()
	if err := s.SetCredential("a", "b"); err != nil {
		t.Error(err)
	}
}

func TestEnvironmentsAreChangedByName(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir, dir)
	for _, name := range []string{"dev", "staging", "prod"} {
		if err := s.AddEnvironment(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.AddEnvironment("dev"); err == nil {
		t.Error("duplicate name accepted")
	}
	if err := errors.Join(s.SetActiveEnvironment("staging"), s.DeleteEnvironment("dev")); err != nil {
		t.Fatal(err)
	}
	if envs := s.LoadEnvironments(); envs.Environments[envs.ActiveIndex].Name != "staging" {
		t.Errorf("deleting another environment changed the active one: %+v", envs)
	}
	if err := s.SetEnvironmentVariable("dev", "a", "1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v", err)
	}

	if err := atomicWrite(s.environmentsPath(), []byte(`{"environments":[{"name":"a"},{"name":"a"},{"name":"a (2)"}]}`)); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, env := range s.LoadEnvironments().Environments {
		seen[env.Name] = true
	}
	if len(seen) != 3 {
		t.Errorf("names are not unique: %v", seen)
	}
}

func TestUpdateSettingsKeepsOtherChanges(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir, dir)
	if _, err := s.UpdateSettings(Settings{}, Settings{Proxy: "none"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.UpdateSettings(Settings{}, Settings{TimeoutSeconds: 5})
	if want := (Settings{Proxy: "none", TimeoutSeconds: 5}); err != nil || got != want || s.LoadSettings() != want {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestRemoveHistoryKeepsNewerEntries(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir, dir)
	s.AddHistory(HistoryEntry{URL: "old"})
	shown := s.LoadHistory().Entries
	s.AddHistory(HistoryEntry{URL: "new"})
	if err := s.RemoveHistory(shown[0]); err != nil {
		t.Fatal(err)
	}
	if got := s.LoadHistory().Entries; len(got) != 1 || got[0].URL != "new" {
		t.Errorf("got %+v", got)
	}
}
