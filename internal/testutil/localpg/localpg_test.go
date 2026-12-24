package localpg

import (
	"context"
	"debug/buildinfo"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// tempDir is a directory on the drive of the cache; the system's own temporary directory may be short of
// space.
func tempDir(t *testing.T) string {
	t.Helper()
	cache, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(cache, "work")
	if err := os.MkdirAll(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(parent, "test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

// The supervisor is a program that runs on every developer's machine, so go.sum must vouch for it.
func TestSupervisorIsBuiltFromTheVerifiedModule(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), supervisorBuild)
	defer cancel()
	dir := tempDir(t)
	path, err := buildSupervisor(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := embeddedModule + "/cmd/embedded-postgres"; info.Path != want {
		t.Errorf("program is %s, want %s", info.Path, want)
	}
	root, err := moduleRoot()
	if err != nil {
		t.Fatal(err)
	}
	sums, err := os.ReadFile(filepath.Join(root, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	if line := info.Main.Path + " " + info.Main.Version + " " + info.Main.Sum + "\n"; info.Main.Sum == "" || !strings.Contains(string(sums), line) {
		t.Errorf("go.sum does not contain %q", line)
	}

	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	again, err := buildSupervisor(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if again != path || !os.SameFile(before, after) {
		t.Errorf("the second call built %s again", again)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Errorf("files left behind: %v, %v", entries, err)
	}
}

func TestCancellingInterruptsAStartThatWaits(t *testing.T) {
	cache, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	o := Options{Dir: cache, DataDir: filepath.Join(tempDir(t), "data"), Password: "test-only"}

	startCtx, cancelStart := context.WithTimeout(context.Background(), startTimeout)
	defer cancelStart()
	first, err := Start(startCtx, o)
	if err != nil {
		t.Fatal(err)
	}
	stopped := false
	defer func() {
		if !stopped {
			_ = first.Stop()
		}
	}()

	// The second server waits for the data of the first one.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		second, err := Start(ctx, o)
		if err == nil {
			err = errors.Join(errors.New("two servers use the same data"), second.Stop())
		}
		result <- err
	}()
	select {
	case err := <-result:
		t.Fatalf("the second start did not wait: %v", err)
	case <-time.After(2 * time.Second):
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the start ignores the cancellation")
	}

	// The context of the start must not limit the life of the server, nor the second start harm it.
	cancelStart()
	time.Sleep(200 * time.Millisecond)
	select {
	case <-first.pg.Done():
		t.Fatalf("the first server stopped: %v", first.pg.Err())
	default:
	}
	stopped = true
	if err := first.Stop(); err != nil {
		t.Error(err)
	}
}
