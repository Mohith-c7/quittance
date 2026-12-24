package secrets

import (
	"fmt"
	"sync"
	"testing"
)

// One MasterKey serves every request of the server.
func TestMasterKeyIsSafeForConcurrentUse(t *testing.T) {
	k := testKey(t, 3)
	var wg sync.WaitGroup
	for n := range 16 {
		wg.Go(func() {
			for i := range 200 {
				want := fmt.Sprint(n, " ", i)
				ciphertext, err := k.Encrypt([]byte(want), here)
				if err != nil {
					t.Error(err)
					return
				}
				if got, err := k.Decrypt(ciphertext, here); err != nil || string(got) != want {
					t.Errorf("Decrypt = %q, %v, want %q", got, err, want)
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestDecryptRejectsOtherVersionsAndEmptyInput(t *testing.T) {
	k := testKey(t, 3)
	ciphertext, err := k.Encrypt([]byte("x"), here)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range [][]byte{nil, {}, []byte("v1"), append([]byte("v2"), ciphertext[2:]...)} {
		if got, err := k.Decrypt(in, here); err == nil || got != nil {
			t.Errorf("Decrypt(%q) = %q, %v", in, got, err)
		}
	}
}
