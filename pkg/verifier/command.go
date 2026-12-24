package verifier

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

// Exit codes of the command.
const (
	ExitVerified           = 0
	ExitFailed             = 1
	ExitUsage              = 2
	ExitSelfConsistentOnly = 3
)

const usage = `Usage: quittance verify <pack> --trusted-key <fingerprint | file> [--checkpoint <file>] [--as-of <time>]

Checks an evidence pack offline, without a network connection or a database.

  --trusted-key  fingerprint of the organisation's ledger key (ed25519:<64 hex characters>), or a file that
                 contains it. Get it from the organisation through a channel you trust, not with the pack.
  --checkpoint   a ledger checkpoint that you received earlier; the pack must continue from it
  --as-of        time in RFC 3339 form; report verified closures whose re-check was overdue then

Exit codes: 0 verified with a trusted key; 1 verification failed; 2 usage or input error;
3 self-consistent only, because no trusted key was given.
`

const maxKeyFileBytes = 4096

// Command runs "quittance verify" and returns its exit code. args excludes the name of the subcommand.
func Command(args []string, stdout, stderr io.Writer) int {
	input := func(err error) int {
		fmt.Fprintf(stderr, "quittance verify: %v\n", err)
		return ExitUsage
	}

	var trustedKey, checkpoint, asOf string
	flags := flag.NewFlagSet("verify", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&trustedKey, "trusted-key", "", "")
	flags.StringVar(&checkpoint, "checkpoint", "", "")
	flags.StringVar(&asOf, "as-of", "", "")
	// The flag package stops at the first argument that is not a flag; the pack may come first.
	var files []string
	for rest := args; ; {
		if err := flags.Parse(rest); errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(stdout, usage)
			return ExitVerified
		} else if err != nil {
			fmt.Fprint(stderr, usage)
			return input(err)
		}
		if flags.NArg() == 0 {
			break
		}
		files = append(files, flags.Arg(0))
		rest = flags.Args()[1:]
	}
	if len(files) != 1 {
		fmt.Fprint(stderr, usage)
		return input(fmt.Errorf("need exactly one pack, got %d", len(files)))
	}

	// An option that is given but empty is a mistake, such as an unset shell variable. Treating it as
	// absent would silently weaken the check.
	var empty error
	flags.Visit(func(f *flag.Flag) {
		if f.Value.String() == "" {
			empty = fmt.Errorf("--%s is empty", f.Name)
		}
	})
	if empty != nil {
		return input(empty)
	}

	var opts Options
	if trustedKey != "" {
		key, err := readTrustedKey(trustedKey)
		if err != nil {
			return input(fmt.Errorf("--trusted-key: %w", err))
		}
		opts.TrustedKey = &key
	}
	if checkpoint != "" {
		raw, err := readFile(checkpoint, evidence.MaxEnvelopeBytes)
		if err != nil {
			return input(fmt.Errorf("--checkpoint: %w", err))
		}
		opts.EarlierCheckpoint = raw
	}
	if asOf != "" {
		t, err := time.Parse(time.RFC3339, asOf)
		if err != nil {
			return input(fmt.Errorf("--as-of: %w", err))
		}
		opts.AsOf = &t
	}
	pack, err := readFile(files[0], evidence.MaxPackBytes)
	if err != nil {
		return input(err)
	}

	result, err := Verify(pack, opts)
	if err != nil {
		fmt.Fprintf(stdout, "VERIFICATION FAILED\n\n%v\n", err)
		return ExitFailed
	}
	if err := result.WriteText(stdout); err != nil {
		return input(fmt.Errorf("write the result: %w", err))
	}
	if result.Status != Verified {
		return ExitSelfConsistentOnly
	}
	return ExitVerified
}

// readTrustedKey accepts a fingerprint, with or without its prefix, or the name of a file that contains one.
func readTrustedKey(value string) (evidence.Digest, error) {
	if key, err := parseFingerprint(value); err == nil {
		return key, nil
	}
	raw, err := readFile(value, maxKeyFileBytes)
	if err != nil {
		return evidence.Digest{}, fmt.Errorf("neither a fingerprint nor a readable file: %w", err)
	}
	key, err := parseFingerprint(strings.TrimSpace(string(raw)))
	if err != nil {
		return key, fmt.Errorf("%s does not contain just a key fingerprint: %w", value, err)
	}
	return key, nil
}

func parseFingerprint(s string) (evidence.Digest, error) {
	return evidence.ParseDigest(strings.TrimPrefix(s, "ed25519:"))
}

func readFile(name string, limit int64) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s is larger than %d bytes", name, limit)
	}
	return data, nil
}
