package vantage

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"uuid"

	"github.com/Mohith-c7/quittance/internal/evidence"
)

// Identity is what a remote vantage point keeps in its state file: who it is, and the secrets that show it.
type Identity struct {
	ID         uuid.UUID
	Name       string
	Credential string
	Key        ed25519.PrivateKey
}

// stateFile is the content of the file. Only the members about the key are there before the enrolment has succeeded.
type stateFile struct {
	VantageID  uuid.UUID       `json:"vantageId,omitzero"`
	Name       string          `json:"name,omitempty"`
	Credential string          `json:"credential,omitempty"`
	PrivateKey evidence.Base64 `json:"privateKey"` // The seed of the Ed25519 key.
}

const maxStateFileBytes = 4096

// ErrNotEnrolled means that there is no identity yet and no token to get one.
var ErrNotEnrolled = errors.New("this vantage point has not enrolled, and there is no enrolment token")

// LoadIdentity reads the state file. It returns false if there is none or if it has no credential, which is so after an
// enrolment that failed.
func LoadIdentity(path string) (id Identity, enrolled bool, err error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Identity{}, false, nil
	}
	if err != nil {
		return Identity{}, false, fmt.Errorf("open the state file: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Identity{}, false, fmt.Errorf("examine the state file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return Identity{}, false, errors.New("the state file is not a regular file")
	}
	if readableByOthers(runtime.GOOS, info.Mode()) {
		return Identity{}, false, fmt.Errorf("the state file has the mode %04o, so others can read its private key; set it to 0600", info.Mode().Perm())
	}
	b, err := io.ReadAll(io.LimitReader(f, maxStateFileBytes+1))
	if err != nil {
		return Identity{}, false, fmt.Errorf("read the state file: %w", err)
	}
	var s stateFile
	if len(b) > maxStateFileBytes || json.Unmarshal(b, &s) != nil || len(s.PrivateKey) != ed25519.SeedSize {
		return Identity{}, false, errors.New("the state file is damaged, or is not one") // Not the reason, which can quote it.
	}
	if s.Credential == "" || s.VantageID == uuid.Nil() {
		return Identity{}, false, nil
	}
	return Identity{ID: s.VantageID, Name: s.Name, Credential: s.Credential, Key: ed25519.NewKeyFromSeed(s.PrivateKey)}, true, nil
}

// readableByOthers judges the mode of the file. Windows has no such mode: the file gets the permissions of its directory there.
func readableByOthers(goos string, mode fs.FileMode) bool {
	return goos != "windows" && mode.Perm()&0o077 != 0
}

// save writes the file as a whole, readable only by its owner: a crash leaves the old one or the new one.
func (s stateFile) save(path string) (err error) {
	b, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("encode the state file: %w", err)
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*") // With mode 0600.
	if err != nil {
		return fmt.Errorf("write the state file: %w", err)
	}
	defer func() {
		if err != nil {
			_ = f.Close() // It may be closed already. Only the first error matters.
			err = fmt.Errorf("write the state file: %w", errors.Join(err, os.Remove(f.Name())))
		}
	}()
	if _, err := f.Write(append(b, '\n')); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Enrol makes a new key and enrols it with the token, which works once. It goes on until the server can be reached, and gives up
// if the server refuses.
//
// The key is written to the state file first. If that is not possible, the token is still good.
func Enrol(ctx context.Context, server *url.URL, token, path string, logger *slog.Logger) (Identity, error) {
	if token == "" {
		return Identity{}, ErrNotEnrolled
	}
	remote, err := NewRemote(server, "")
	if err != nil {
		return Identity{}, err
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return Identity{}, fmt.Errorf("generate a key: %w", err)
	}
	state := stateFile{PrivateKey: key.Seed()}
	if err := state.save(path); err != nil {
		return Identity{}, err
	}
	for failures := 0; ; failures++ {
		var e enrolment
		err := call(ctx, func(ctx context.Context) (err error) {
			e, err = remote.enrol(ctx, token, key)
			return err
		})
		if err == nil {
			state.VantageID, state.Name, state.Credential = e.ID, e.Name, e.Credential
			if err := state.save(path); err != nil {
				return Identity{}, fmt.Errorf("the server has enrolled vantage point %q, but its credential is lost; revoke it and make a new token: %w", e.Name, err)
			}
			return Identity{ID: e.ID, Name: e.Name, Credential: e.Credential, Key: key}, nil
		}
		if answer, ok := errors.AsType[*answerError](err); ok && answer.status < http.StatusInternalServerError && answer.status != http.StatusTooManyRequests && answer.code != "" {
			if answer.code == codeTokenInvalid {
				return Identity{}, errors.New("the server does not accept the enrolment token: it is unknown, used or older than an hour. " +
					"If a vantage point with its name exists now, the answer to an earlier attempt was lost: revoke it. Then make a new token")
			}
			return Identity{}, fmt.Errorf("enrol: %w", err)
		}
		pause := backoff(pollInterval, failures)
		logger.WarnContext(ctx, "cannot enrol yet; trying again", "error", err.Error(), "retry_in", pause.String())
		if !sleep(ctx, pause) {
			return Identity{}, ctx.Err()
		}
	}
}
