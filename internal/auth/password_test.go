package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestHashAndVerify(t *testing.T) {
	h := newHasher()
	encoded, err := h.hash(t.Context(), "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(encoded, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Errorf("hash = %q", encoded)
	}
	again, err := h.hash(t.Context(), "correct horse battery")
	if err != nil || again == encoded {
		t.Errorf("the same password gave the same hash, error = %v", err)
	}

	// The parameters come from the hash, so changing the default keeps old hashes valid.
	h.params = hashParams{memory: 64, time: 1, threads: 1}
	for password, want := range map[string]bool{"correct horse battery": true, "correct horse batterY": false, "": false} {
		if got, err := h.verify(t.Context(), password, encoded); err != nil || got != want {
			t.Errorf("verify(%q) = %t, %v", password, got, err)
		}
	}
}

func TestMalformedHashesAreRefused(t *testing.T) {
	const salt, key = "AAAAAAAAAAAAAAAAAAAAAA", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if _, _, _, err := parseHash("$argon2id$v=19$m=19456,t=2,p=1$" + salt + "$" + key); err != nil {
		t.Fatal(err)
	}
	for _, encoded := range []string{
		"",
		"$argon2i$v=19$m=19456,t=2,p=1$" + salt + "$" + key,
		"$argon2id$v=16$m=19456,t=2,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=4194304,t=2,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=19456,t=1000000,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=19456,t=0,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=19456,t=2,p=0$" + salt + "$" + key,
		"$argon2id$v=19$m=19456,t=2,p=1$" + salt + "$",
		"$argon2id$v=19$m=19456,t=2,p=1$$" + key,
	} {
		if _, err := newHasher().verify(t.Context(), "", encoded); !errors.Is(err, errMalformedHash) {
			t.Errorf("verify with %q: error = %v", encoded, err)
		}
	}
}

func TestWaitingForAHashEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHasher()
		h.idKey = func([]byte, []byte, uint32, uint32, uint8, uint32) []byte { t.Error("hashed"); return nil }
		for range parallelHashes {
			h.slots <- struct{}{}
		}

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := h.hash(ctx, "x"); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("cancelled: error = %v", err)
		}
		start := time.Now()
		if _, err := h.hash(t.Context(), "x"); !errors.Is(err, errBusy) || time.Since(start) != hashQueueTimeout {
			t.Errorf("full: error = %v after %v", err, time.Since(start))
		}

		<-h.slots
		cancelled, cancel := context.WithCancel(t.Context())
		cancel()
		for range 20 {
			if _, err := h.hash(cancelled, "x"); !errors.Is(err, context.Canceled) {
				t.Errorf("cancelled with a free slot: error = %v", err)
			}
		}
	})
}
