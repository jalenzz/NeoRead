package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

func TestBeforeQuitFlushesThenCallsQuitEvenWhenCloseEventQuittingIsFalse(t *testing.T) {
	s := newAppState()
	fakeWin := &mygo.Window{}
	s.window = fakeWin

	var mu sync.Mutex
	var steps []string
	done := make(chan struct{})
	s.hooks = &lifecycleHooks{
		isDarwin: true,
		closeWindow: func(w *mygo.Window) {
			mu.Lock()
			steps = append(steps, "closeWindow")
			mu.Unlock()
			// Simulate mygo: OnBeforeQuit prevented default so CloseEvent.Quitting is false.
			s.handleClose(&mygo.CloseEvent{Window: w, Quitting: false})
		},
		flush: func(w *mygo.Window) flushResult {
			mu.Lock()
			steps = append(steps, "flush")
			mu.Unlock()
			return flushResult{}
		},
		hideWindow: func(*mygo.Window) {
			mu.Lock()
			steps = append(steps, "hide")
			mu.Unlock()
		},
		destroyWindow: func(*mygo.Window) {
			mu.Lock()
			steps = append(steps, "destroy")
			mu.Unlock()
		},
		quit: func() {
			mu.Lock()
			steps = append(steps, "quit")
			mu.Unlock()
			close(done)
		},
		relaunch: func() {
			t.Error("unexpected relaunch on quit")
		},
	}

	if !s.handleBeforeQuit() {
		t.Fatal("first OnBeforeQuit should prevent default to allow async flush")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Quit after flush")
	}

	// Second OnBeforeQuit triggered by mygo.App.Quit() must NOT prevent default.
	if s.handleBeforeQuit() {
		t.Fatal("second OnBeforeQuit after flush must not prevent default")
	}

	mu.Lock()
	defer mu.Unlock()
	want := []string{"closeWindow", "flush", "destroy", "quit"}
	if len(steps) != len(want) {
		t.Fatalf("steps = %v want %v", steps, want)
	}
	for i := range want {
		if steps[i] != want[i] {
			t.Fatalf("steps = %v want %v", steps, want)
		}
	}
}

func TestBeforeQuitCanceledOnFlushFailureKeepsQuittingFalse(t *testing.T) {
	s := newAppState()
	fakeWin := &mygo.Window{}
	s.window = fakeWin

	done := make(chan struct{})
	shown := false
	s.hooks = &lifecycleHooks{
		isDarwin: true,
		closeWindow: func(w *mygo.Window) {
			s.handleClose(&mygo.CloseEvent{Window: w, Quitting: false})
		},
		flush: func(*mygo.Window) flushResult {
			return flushResult{error: "disk full"}
		},
		showWindow: func(*mygo.Window) {
			shown = true
		},
		confirmFlushFailure: func(*mygo.Window, string) bool {
			defer close(done)
			return false // user clicks "返回阅读"
		},
		hideWindow:    func(*mygo.Window) {},
		destroyWindow: func(*mygo.Window) { t.Error("should not destroy on cancel") },
		quit:          func() { t.Error("should not quit on cancel") },
		relaunch:      func() { t.Error("should not relaunch on cancel") },
	}

	if !s.handleBeforeQuit() {
		t.Fatal("expected preventDefault")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for flush failure confirmation")
	}
	// Allow finishClose to clear flags after confirmFlushFailure returns.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		reset := !s.closing && !s.quitRequested && !s.quitting && !s.flushed
		s.mu.Unlock()
		if reset {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !shown || s.closing || s.quitRequested || s.quitting || s.flushed {
		t.Fatalf("state not cleanly reset after cancel: shown=%v closing=%v quitRequested=%v quitting=%v flushed=%v",
			shown, s.closing, s.quitRequested, s.quitting, s.flushed)
	}
}

func TestRequestRestartFlushesAndCallsRelaunch(t *testing.T) {
	s := newAppState()
	fakeWin := &mygo.Window{}
	s.window = fakeWin

	done := make(chan struct{})
	s.hooks = &lifecycleHooks{
		isDarwin: true,
		closeWindow: func(w *mygo.Window) {
			s.handleClose(&mygo.CloseEvent{Window: w, Quitting: false})
		},
		flush:         func(*mygo.Window) flushResult { return flushResult{} },
		hideWindow:    func(*mygo.Window) {},
		destroyWindow: func(*mygo.Window) {},
		quit:          func() { t.Error("expected relaunch, not quit") },
		relaunch:      func() { close(done) },
	}

	if !s.requestRestart(nil) {
		t.Fatal("expected requestRestart to succeed")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Relaunch")
	}
}

func TestMoveLibraryFlushesBeforeStoppingBackendAndMigrating(t *testing.T) {
	s := newAppState()
	fakeWin := &mygo.Window{}
	s.window = fakeWin

	var mu sync.Mutex
	var steps []string
	relaunched := make(chan struct{})
	resolved := make(chan bool, 1)

	s.hooks = &lifecycleHooks{
		isDarwin: true,
		closeWindow: func(w *mygo.Window) {
			s.handleClose(&mygo.CloseEvent{Window: w, Quitting: false})
		},
		flush: func(*mygo.Window) flushResult {
			mu.Lock()
			steps = append(steps, "flush")
			mu.Unlock()
			return flushResult{}
		},
		stopBackend: func() error {
			mu.Lock()
			steps = append(steps, "stopBackend")
			mu.Unlock()
			return nil
		},
		migrateLibrary: func(source, destination string) error {
			mu.Lock()
			steps = append(steps, "migrate:"+source+"->"+destination)
			mu.Unlock()
			return nil
		},
		saveLibrary: func(userData, destination string) error {
			mu.Lock()
			steps = append(steps, "save:"+destination)
			mu.Unlock()
			return nil
		},
		hideWindow: func(*mygo.Window) { t.Error("move library should keep window visible during flush/migration") },
		destroyWindow: func(*mygo.Window) {
			mu.Lock()
			steps = append(steps, "destroy")
			mu.Unlock()
		},
		quit: func() { t.Error("expected relaunch after move") },
		relaunch: func() {
			mu.Lock()
			steps = append(steps, "relaunch")
			mu.Unlock()
			close(relaunched)
		},
	}

	move := &pendingLibraryMove{
		source:      "/old",
		destination: "/new",
		userData:    "/ud",
		resolve:     func(ok bool) { resolved <- ok },
	}
	if !s.requestRestart(move) {
		t.Fatal("expected requestRestart(move) to accept")
	}
	select {
	case ok := <-resolved:
		if !ok {
			t.Fatal("expected move to resolve true")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for move resolution")
	}
	select {
	case <-relaunched:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for relaunch")
	}

	mu.Lock()
	defer mu.Unlock()
	want := []string{"flush", "stopBackend", "migrate:/old->/new", "save:/new", "destroy", "relaunch"}
	if len(steps) != len(want) {
		t.Fatalf("steps = %v want %v", steps, want)
	}
	for i := range want {
		if steps[i] != want[i] {
			t.Fatalf("steps = %v want %v", steps, want)
		}
	}
}

func TestMoveLibraryAbortsOnFlushFailureAndDoesNotTouchBackend(t *testing.T) {
	s := newAppState()
	fakeWin := &mygo.Window{}
	s.window = fakeWin

	resolved := make(chan bool, 1)
	s.hooks = &lifecycleHooks{
		isDarwin: true,
		closeWindow: func(w *mygo.Window) {
			s.handleClose(&mygo.CloseEvent{Window: w, Quitting: false})
		},
		flush: func(*mygo.Window) flushResult {
			return flushResult{error: "save failed"}
		},
		showWindow:          func(*mygo.Window) {},
		confirmFlushFailure: func(*mygo.Window, string) bool { return false },
		stopBackend: func() error {
			t.Error("must not stop backend if flush failed")
			return nil
		},
		migrateLibrary: func(string, string) error {
			t.Error("must not migrate if flush failed")
			return nil
		},
		saveLibrary: func(string, string) error {
			t.Error("must not save library location if flush failed")
			return nil
		},
		destroyWindow: func(*mygo.Window) {},
		quit:          func() {},
		relaunch:      func() {},
	}

	move := &pendingLibraryMove{
		source:      "/old",
		destination: "/new",
		resolve:     func(ok bool) { resolved <- ok },
	}
	if !s.requestRestart(move) {
		t.Fatal("expected requestRestart(move)")
	}
	if ok := <-resolved; ok {
		t.Fatal("expected move to resolve false on flush failure")
	}
}

func TestMoveLibraryFailureNotifiesAndDoesNotSaveNewLocation(t *testing.T) {
	s := newAppState()
	fakeWin := &mygo.Window{}
	s.window = fakeWin

	resolved := make(chan bool, 1)
	relaunched := make(chan struct{})
	notified := false
	s.hooks = &lifecycleHooks{
		isDarwin: true,
		closeWindow: func(w *mygo.Window) {
			s.handleClose(&mygo.CloseEvent{Window: w, Quitting: false})
		},
		flush:       func(*mygo.Window) flushResult { return flushResult{} },
		stopBackend: func() error { return nil },
		migrateLibrary: func(string, string) error {
			return errors.New("no space left")
		},
		saveLibrary: func(string, string) error {
			t.Error("must not save destination when migration fails")
			return nil
		},
		showWindow: func(*mygo.Window) {},
		notifyMoveFailure: func(_ *mygo.Window, existing bool, err error) {
			if existing || err == nil {
				t.Errorf("unexpected notify args: existing=%v err=%v", existing, err)
			}
			notified = true
		},
		destroyWindow: func(*mygo.Window) {},
		quit:          func() { t.Error("expected relaunch to reopen original library") },
		relaunch:      func() { close(relaunched) },
	}

	move := &pendingLibraryMove{
		source:      "/old",
		destination: "/new",
		resolve:     func(ok bool) { resolved <- ok },
	}
	s.requestRestart(move)
	if ok := <-resolved; ok {
		t.Fatal("expected move to resolve false")
	}
	<-relaunched
	if !notified {
		t.Fatal("expected failure dialog")
	}
}

func TestAllowPagePermissionRestrictsToLocalFontsOnAppOrigin(t *testing.T) {
	origin := "http://127.0.0.1:4321"
	if !allowPagePermission(mygo.PermissionRequest{Origin: origin, Permissions: []mygo.Permission{"local-fonts"}}, origin) {
		t.Fatal("expected own origin local-fonts to be allowed")
	}
	for _, tc := range []mygo.PermissionRequest{
		{Origin: origin, Permissions: []mygo.Permission{mygo.PermissionCamera}},
		{Origin: origin, Permissions: []mygo.Permission{mygo.PermissionMicrophone}},
		{Origin: origin, Permissions: []mygo.Permission{mygo.PermissionGeolocation}},
		{Origin: origin, Permissions: []mygo.Permission{mygo.PermissionNotifications}},
		{Origin: origin, Permissions: []mygo.Permission{"local-fonts", mygo.PermissionCamera}},
		{Origin: origin, Permissions: nil},
		{Origin: "https://evil.example", Permissions: []mygo.Permission{"local-fonts"}},
	} {
		if allowPagePermission(tc, origin) {
			t.Fatalf("expected permission request %+v to be denied", tc)
		}
	}
}

func TestQueueOpenedReopensWindowWhenClosed(t *testing.T) {
	d := newDesktop()
	opened := make(chan struct{}, 1)
	d.onNeedWindow = func() {
		opened <- struct{}{}
	}
	d.queueOpened(openedFiles{Documents: []string{"doc1"}})
	select {
	case <-opened:
	case <-time.After(time.Second):
		t.Fatal("expected queueOpened to request opening main window when window is nil")
	}
	batches := d.TakeOpenedFiles()
	if len(batches) != 1 || len(batches[0].Documents) != 1 || batches[0].Documents[0] != "doc1" {
		t.Fatalf("unexpected pending batches: %+v", batches)
	}
}

func TestConcurrentLargePaperRecordsAreRaceFree(t *testing.T) {
	d := newDesktop()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				d.mergeLargePapers(map[string]string{fmt.Sprintf("%d-%d", i, j): "/tmp/big.pdf"})
			}
		}()
	}
	wg.Wait()
	d.mu.Lock()
	count := len(d.largePapers)
	d.mu.Unlock()
	if count != 40 {
		t.Fatalf("expected 40 recorded large papers, got %d", count)
	}
}

func TestImportPathsRunsInProcess(t *testing.T) {
	local := testLocalServer(t)
	dir := t.TempDir()
	note := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(note, []byte("not a document"), 0o644); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(dir, "broken.pdf")
	if err := os.WriteFile(broken, []byte("not a pdf"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, _, err := local.importPaths([]string{note}, "papers", false, "")
	if err != nil || len(res.Documents) != 0 {
		t.Fatalf("unsupported files are skipped: %+v %v", res, err)
	}
	if _, _, err := local.importPaths([]string{broken}, "papers", false, ""); err == nil {
		t.Fatal("an invalid PDF must fail to import")
	}
	if _, err := os.Stat(broken); err != nil {
		t.Fatal("the original file must stay in place:", err)
	}
}

func TestDetectAndDeclineReaderMigration(t *testing.T) {
	appData := t.TempDir()
	userData := filepath.Join(appData, "NeoRead")
	legacy := filepath.Join(appData, "Reader")

	// Nothing exists -> none
	status, err := detectReaderMigration(appData, userData)
	if err != nil || status != "none" {
		t.Fatalf("got %q %v", status, err)
	}

	// Legacy Reader library exists -> required
	if err := os.MkdirAll(filepath.Join(legacy, "library"), 0o700); err != nil {
		t.Fatal(err)
	}
	status, err = detectReaderMigration(appData, userData)
	if err != nil || status != "required" {
		t.Fatalf("got %q %v", status, err)
	}

	// Decline -> declined
	if err := declineReaderMigration(userData); err != nil {
		t.Fatal(err)
	}
	status, err = detectReaderMigration(appData, userData)
	if err != nil || status != "declined" {
		t.Fatalf("got %q %v", status, err)
	}

	// Copying state -> resume
	journal := `{"schemaVersion":1,"migrations":{"reader-to-neoread":{"status":"copying"}}}`
	if err := os.WriteFile(filepath.Join(userData, "migrations.json"), []byte(journal), 0o600); err != nil {
		t.Fatal(err)
	}
	status, err = detectReaderMigration(appData, userData)
	if err != nil || status != "resume" {
		t.Fatalf("got %q %v", status, err)
	}
}
