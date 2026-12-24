package secrets

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"uuid"
)

func testKey(t *testing.T, fill byte) *MasterKey {
	t.Helper()
	k, err := ParseMasterKey(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{fill}, 32)))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

var here = Location{
	Table: "signing_keys", Column: "private_key",
	OrgID: uuid.MustParse("0197f1c0-0000-7000-8000-000000000001"),
	RowID: uuid.MustParse("0197f1c0-0000-7000-8000-000000000002"),
}

func TestEncryptDecrypt(t *testing.T) {
	k := testKey(t, 1)
	for _, plaintext := range []string{"", "x", strings.Repeat("secret ", 1000)} {
		ciphertext, err := k.Encrypt([]byte(plaintext), here)
		if err != nil {
			t.Fatal(err)
		}
		if want := 2 + 8 + 12 + len(plaintext) + 16; len(ciphertext) != want {
			t.Errorf("ciphertext has %d bytes, want %d", len(ciphertext), want)
		}
		if !bytes.HasPrefix(ciphertext, append([]byte("v1"), k.id[:]...)) {
			t.Errorf("ciphertext does not start with the version and the key id")
		}
		got, err := k.Decrypt(ciphertext, here)
		if err != nil || string(got) != plaintext {
			t.Errorf("Decrypt = %d bytes, %v", len(got), err)
		}
	}
}

func TestDecryptRejectsEveryChangedByteAndLength(t *testing.T) {
	k := testKey(t, 1)
	ciphertext, err := k.Encrypt([]byte("ledger key"), here)
	if err != nil {
		t.Fatal(err)
	}
	for i := range ciphertext {
		changed := bytes.Clone(ciphertext)
		changed[i] ^= 0x01
		want := ErrDecrypt
		if i >= len(version) && i < headerSize {
			want = ErrWrongKey
		}
		if got, err := k.Decrypt(changed, here); !errors.Is(err, want) || got != nil {
			t.Errorf("byte %d changed: %q, %v, want %v", i, got, err, want)
		}
		if got, err := k.Decrypt(ciphertext[:i], here); err == nil || got != nil {
			t.Errorf("cut to %d bytes: %q, %v", i, got, err)
		}
	}
	if _, err := k.Decrypt(append(bytes.Clone(ciphertext), 0), here); !errors.Is(err, ErrDecrypt) {
		t.Errorf("one byte appended: %v", err)
	}
}

func TestDecryptBindsTheLocation(t *testing.T) {
	k := testKey(t, 1)
	ciphertext, err := k.Encrypt([]byte("ledger key"), here)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Location){
		"table":  func(l *Location) { l.Table = "connectors" },
		"column": func(l *Location) { l.Column = "public_key" },
		"org":    func(l *Location) { l.OrgID = l.RowID },
		"row":    func(l *Location) { l.RowID = l.OrgID },
	} {
		at := here
		change(&at)
		if _, err := k.Decrypt(ciphertext, at); !errors.Is(err, ErrDecrypt) {
			t.Errorf("other %s: %v, want ErrDecrypt", name, err)
		}
	}
	ad, err := here.associatedData()
	if want := "signing_keys|private_key|0197f1c0-0000-7000-8000-000000000001|0197f1c0-0000-7000-8000-000000000002"; err != nil || string(ad) != want {
		t.Errorf("associated data = %q, %v", ad, err)
	}
	for _, bad := range []string{"", "a|b", "Table"} {
		at := here
		at.Table = bad
		if _, err := k.Encrypt(nil, at); err == nil {
			t.Errorf("table name %q was accepted", bad)
		}
	}
}

func TestDecryptWithAnotherKey(t *testing.T) {
	ciphertext, err := testKey(t, 1).Encrypt([]byte("ledger key"), here)
	if err != nil {
		t.Fatal(err)
	}
	other := testKey(t, 2)
	if _, err := other.Decrypt(ciphertext, here); !errors.Is(err, ErrWrongKey) {
		t.Errorf("error = %v, want ErrWrongKey", err)
	}
	// The key id is only a label. Forging it must not help.
	copy(ciphertext[len(version):headerSize], other.id[:])
	if _, err := other.Decrypt(ciphertext, here); !errors.Is(err, ErrDecrypt) {
		t.Errorf("forged key id: %v, want ErrDecrypt", err)
	}
}

func TestNoncesAreUnique(t *testing.T) {
	k := testKey(t, 1)
	seen := map[string]bool{}
	for range 10000 {
		ciphertext, err := k.Encrypt([]byte("same"), here)
		if err != nil {
			t.Fatal(err)
		}
		nonce := string(ciphertext[headerSize : headerSize+12])
		if seen[nonce] {
			t.Fatal("a nonce was used twice")
		}
		seen[nonce] = true
	}
}

func TestParseMasterKey(t *testing.T) {
	valid := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	if _, err := ParseMasterKey(valid + "\r\n"); err != nil {
		t.Errorf("trailing line break: %v", err)
	}
	for name, value := range map[string]string{
		"empty":      "",
		"not base64": "canary-canary-canary!",
		"31 bytes":   base64.StdEncoding.EncodeToString(make([]byte, 31)),
		"33 bytes":   base64.StdEncoding.EncodeToString(make([]byte, 33)),
	} {
		if _, err := ParseMasterKey(value); err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), "canary") {
			t.Errorf("%s: the error repeats the value: %v", name, err)
		}
	}
}

func TestMasterKeyIsNotPrinted(t *testing.T) {
	k := testKey(t, 7)
	for _, format := range []string{"%v", "%+v", "%#v", "%s"} {
		if got := fmt.Sprintf(format, k); got != "[master key]" {
			t.Errorf("%s printed %s", format, got)
		}
	}
	var log bytes.Buffer
	slog.New(slog.NewJSONHandler(&log, nil)).Info("start", "key", k)
	if !strings.Contains(log.String(), `"key":"[master key]"`) {
		t.Errorf("logged %s", log.String())
	}
}
