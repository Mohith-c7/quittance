package internal_test

import (
	"encoding/json"
	"net"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// Somebody who follows docs/development/try-the-loop.md on a new Windows computer has Node.js and Go, and a PowerShell that runs
// no scripts, so also not the npm.ps1 that "npm" is there. What the guide and the starter tell them to type has to work.
func TestTheStarterOfTheLabSaysHowToGetPnpm(t *testing.T) {
	var web struct{ PackageManager string }
	if err := json.Unmarshal([]byte(readFile(t, "../web/package.json")), &web); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(web.PackageManager, "pnpm@") {
		t.Fatalf("packageManager = %q", web.PackageManager)
	}
	const windowsCommand = "npm.cmd install --global "
	first, _, _ := strings.Cut(readFile(t, "../docs/development/try-the-loop.md"), "\n## 2.")
	if !strings.Contains(first, "\n  "+windowsCommand+web.PackageManager+"\n") {
		t.Errorf("section 1 of the guide does not say: %s%s", windowsCommand, web.PackageManager)
	}

	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is not installed")
	}
	// A repository of its own, or the test would meet the lab of a developer.
	root, bin := t.TempDir(), t.TempDir()
	script := filepath.Join(root, "scripts", "lab", "try-quittance.mjs")
	write(t, script, readFile(t, "../scripts/lab/try-quittance.mjs"), 0o644)
	write(t, filepath.Join(root, "web", "package.json"), readFile(t, "../web/package.json"), 0o644)
	want := "npm install --global "
	if runtime.GOOS == "windows" {
		want = windowsCommand
		write(t, filepath.Join(bin, "go.cmd"), "@echo go version go1.27.5 windows/amd64\r\n", 0o755)
	} else {
		write(t, filepath.Join(bin, "go"), "#!/bin/sh\necho go version go1.27.5 linux/amd64\n", 0o755)
	}
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := free.Addr().(*net.TCPAddr).Port
	if err := free.Close(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), node, script, strconv.Itoa(port))
	cmd.Env = append(envWithout("PATH=", "Path="), "PATH="+bin)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "pnpm is missing.") || strings.Contains(string(out), "Go is") {
		t.Fatalf("err = %v, want only pnpm to be missing\n%s", err, out)
	}
	if !strings.Contains(string(out), ": "+want+web.PackageManager+"\n") {
		t.Errorf("the starter does not say: %s%s\n%s", want, web.PackageManager, out)
	}
}
