package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

const (
	saltSize = 16
	keySize  = 32
	// maxMemory bounds what a stored hash can make the server allocate, in KiB.
	maxMemory = 19 << 10
	maxTime   = 10

	parallelHashes = 2
	// hashQueueTimeout answers sooner than most proxies give up.
	hashQueueTimeout = 20 * time.Second
)

type hashParams struct {
	memory  uint32 // KiB
	time    uint32
	threads uint8
}

var defaultParams = hashParams{memory: 19 << 10, time: 2, threads: 1}

var errMalformedHash = errors.New("malformed password hash")

// hasher computes Argon2id. Its slots are what bounds the memory used by
// parallel sign-ins, so every hash must go through derive.
type hasher struct {
	params  hashParams
	slots   chan struct{}
	timeout time.Duration
	idKey   func(password, salt []byte, time, memory uint32, threads uint8, keyLen uint32) []byte
}

func newHasher() *hasher {
	return &hasher{defaultParams, make(chan struct{}, parallelHashes), hashQueueTimeout, argon2.IDKey}
}

func (h *hasher) derive(ctx context.Context, password string, salt []byte, params hashParams) ([]byte, error) {
	timer := time.NewTimer(h.timeout)
	defer timer.Stop()
	select {
	case h.slots <- struct{}{}:
	case <-timer.C:
		return nil, errBusy
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-h.slots }()
	// Both cases can be ready at once.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return h.idKey([]byte(password), salt, params.time, params.memory, params.threads, keySize), nil
}

// hash returns the password's hash in the standard text format, which includes
// the salt and the parameters.
func (h *hasher) hash(ctx context.Context, password string) (string, error) {
	salt := make([]byte, saltSize)
	_, _ = rand.Read(salt) // It never fails.
	key, err := h.derive(ctx, password, salt, h.params)
	if err != nil {
		return "", err
	}
	return formatHash(h.params, salt, key), nil
}

func (h *hasher) verify(ctx context.Context, password, encoded string) (bool, error) {
	params, salt, want, err := parseHash(encoded)
	if err != nil {
		return false, err
	}
	key, err := h.derive(ctx, password, salt, params)
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(key, want) == 1, nil
}

// verifyNothing takes as long as verify does, for accounts that do not exist.
func (h *hasher) verifyNothing(ctx context.Context, password string) error {
	_, err := h.derive(ctx, password, make([]byte, saltSize), h.params)
	return err
}

func formatHash(params hashParams, salt, key []byte) string {
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, params.memory, params.time, params.threads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
}

func parseHash(encoded string) (params hashParams, salt, key []byte, err error) {
	fail := func() (hashParams, []byte, []byte, error) { return hashParams{}, nil, nil, errMalformedHash }
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return fail()
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &params.memory, &params.time, &params.threads); err != nil {
		return fail()
	}
	if params.memory == 0 || params.memory > maxMemory || params.time == 0 || params.time > maxTime || params.threads == 0 {
		return fail()
	}
	salt, saltErr := base64.RawStdEncoding.DecodeString(parts[4])
	key, keyErr := base64.RawStdEncoding.DecodeString(parts[5])
	if saltErr != nil || keyErr != nil || len(salt) < 8 || len(key) != keySize {
		return fail()
	}
	return params, salt, key, nil
}
