package testutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// BashPath returns the bash with which tests run the scripts of the repository.
func BashPath(t testing.TB) string {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if runtime.GOOS == "windows" && (err != nil || strings.Contains(strings.ToLower(bash), "system32")) {
		// That one belongs to WSL. Git for Windows brings its own.
		bash = `C:\Program Files\Git\usr\bin\bash.exe`
		_, err = os.Stat(bash)
	}
	if err != nil {
		t.Fatalf("these tests need bash: %v", err)
	}
	return bash
}

// FakeProgram writes a shell script and returns a PATH on which it hides the real program.
func FakeProgram(t testing.TB, name, script string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return "PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH")
}
