package verifier_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mohith-c7/quittance/internal/evidence"
	"github.com/Mohith-c7/quittance/internal/evidence/evidencetest"
	"github.com/Mohith-c7/quittance/pkg/verifier"
)

func TestCommand(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		t.Helper()
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	l, _ := evidencetest.FullScenario(t)
	key := l.Fingerprint().String()
	pack := write("pack.json", marshal(t, l.Pack(1, 0)))
	broken := l.Pack(1, 0)
	broken.Entries[3].Envelope = broken.Entries[4].Envelope
	brokenPack := write("broken.json", marshal(t, broken))
	keyFile := write("key.txt", []byte(evidence.FormatFingerprint(l.Fingerprint())+"\r\n"))
	checkpoint := write("checkpoint.json", l.Checkpoint().Bytes())
	garbage := write("garbage", []byte("\x1b[31mnot a pack"))

	tests := []struct {
		name string
		args []string
		code int
		out  string // expected in the output of the exit code: stdout for 0, 1 and 3, stderr for 2
	}{
		{"trusted fingerprint", []string{pack, "--trusted-key", key}, 0, "VERIFIED\n"},
		{"trusted fingerprint with prefix, flags first", []string{"--trusted-key=ed25519:" + key, pack}, 0, "<- your trusted key"},
		{"trusted key file", []string{"-trusted-key", keyFile, pack}, 0, "VERIFIED\n"},
		{"all options", []string{pack, "--trusted-key", key, "--checkpoint", checkpoint, "--as-of", "2027-01-01T00:00:00+05:30"}, 0, "overdue re-check as of 2026-12-31T18:30:00Z: 1"},
		{"no trusted key", []string{pack}, 3, "SELF-CONSISTENT ONLY — signer not authenticated"},
		{"help", []string{"--help"}, 0, "Usage: quittance verify"},

		{"foreign trusted key", []string{pack, "--trusted-key", strings.Repeat("ab", 32)}, 1, "trusted-key-not-in-lineage"},
		{"broken pack", []string{brokenPack, "--trusted-key", key}, 1, "ledger entry 4: entry-digest"},
		{"broken pack without a trusted key", []string{brokenPack}, 1, "VERIFICATION FAILED"},
		{"not a pack", []string{garbage, "--trusted-key", key}, 1, "pack-format"},
		{"earlier checkpoint is not a checkpoint", []string{pack, "--trusted-key", key, "--checkpoint", garbage}, 1, "earlier-checkpoint"},

		{"no pack", nil, 2, "exactly one pack"},
		{"two packs", []string{pack, pack}, 2, "exactly one pack"},
		{"pack does not exist", []string{filepath.Join(dir, "none"), "--trusted-key", key}, 2, "none"},
		{"pack is a directory", []string{dir}, 2, "quittance verify:"},
		{"unknown flag", []string{pack, "--insecure"}, 2, "insecure"},
		{"trusted key empty", []string{pack, "--trusted-key", ""}, 2, "--trusted-key is empty"},
		{"trusted key without a value", []string{pack, "--trusted-key"}, 2, "trusted-key"},
		{"trusted key cut short", []string{pack, "--trusted-key", key[:60]}, 2, "neither a fingerprint nor a readable file"},
		{"trusted key file with something else", []string{pack, "--trusted-key", garbage}, 2, "does not contain just a key fingerprint"},
		{"checkpoint does not exist", []string{pack, "--trusted-key", key, "--checkpoint", filepath.Join(dir, "none")}, 2, "--checkpoint"},
		{"time without a zone", []string{pack, "--trusted-key", key, "--as-of", "2027-01-01"}, 2, "--as-of"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := verifier.Command(tt.args, &stdout, &stderr)
			if code != tt.code {
				t.Errorf("exit code %d, want %d", code, tt.code)
			}
			out, other := &stdout, &stderr
			if tt.code == verifier.ExitUsage {
				out, other = other, out
			}
			if !strings.Contains(out.String(), tt.out) {
				t.Errorf("output lacks %q:\n%s", tt.out, out.String())
			}
			if other.Len() != 0 {
				t.Errorf("unexpected output on the other stream:\n%s", other.String())
			}
			if strings.Contains(out.String(), "\x1b") {
				t.Error("a control character of the input reached the output")
			}
		})
	}
}

func TestFailureNamesEntryAndRuleWithoutControlCharacters(t *testing.T) {
	f := &verifier.Failure{Step: 8, Rule: verifier.RuleVerdict, Seq: 17, Detail: "bad \x1b[2J\nvalue"}
	if got, want := f.Error(), "ledger entry 17: verdict-mismatch (step 8): bad \ufffd[2J\ufffdvalue"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}
