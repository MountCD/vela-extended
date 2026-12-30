package account

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/text/unicode/norm"
)

const passwordPrefix = "$argon2id$v=19$m=65536,t=3,p=4$" // #nosec G101 -- public PHC parameters

// ErrWeakPassword describes a password that fails the enrollment rules.
type ErrWeakPassword struct{ Reason string }

func (e ErrWeakPassword) Error() string { return e.Reason }

// Hasher implements the bounded Argon2id password profile. Its zero value is ready to use.
type Hasher struct{}

var hashSlots = make(chan struct{}, 4)

func derive(ctx context.Context, password string, salt []byte, memory, passes uint32, lanes uint8) ([]byte, error) {
	return withHashSlot(ctx, func() []byte {
		return argon2.IDKey([]byte(password), salt, passes, memory, lanes, 32)
	})
}

func withHashSlot(ctx context.Context, hash func() []byte) ([]byte, error) {
	select {
	case hashSlots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-hashSlots }()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return hash(), nil
}

func normalizePassword(password string) (string, error) {
	if len(password) > 1024 || !utf8.ValidString(password) {
		return "", errors.New("password must be valid UTF-8 and at most 1024 bytes")
	}
	return norm.NFKC.String(password), nil
}

// CheckNew checks the permanent password enrollment rules.
func CheckNew(password, username string) error {
	normalized, err := normalizePassword(password)
	if err != nil {
		return ErrWeakPassword{err.Error()}
	}
	if utf8.RuneCountInString(normalized) < 15 {
		return ErrWeakPassword{"Use at least 15 characters."}
	}
	distinct := make(map[rune]struct{})
	for _, r := range normalized {
		distinct[r] = struct{}{}
	}
	if len(distinct) < 5 {
		return ErrWeakPassword{"This password is too simple."}
	}
	if strings.EqualFold(normalized, username) {
		return ErrWeakPassword{"Choose a different password."}
	}
	return nil
}

// Hash generates a salted hash using the current profile.
func (Hasher) Hash(ctx context.Context, password string) (string, error) {
	normalized, err := normalizePassword(password)
	if err != nil {
		return "", err
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	digest, err := derive(ctx, normalized, salt, 65536, 3, 4)
	if err != nil {
		return "", err
	}
	return passwordPrefix + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(digest), nil
}

func parseCost(field, prefix string, min, max uint32) (uint32, bool) {
	value, ok := strings.CutPrefix(field, prefix)
	n, err := strconv.ParseUint(value, 10, 32)
	return uint32(n), ok && err == nil && n >= uint64(min) && n <= uint64(max) && value == strconv.FormatUint(n, 10)
}

func parsePHC(encoded string) (memory, passes, lanes uint32, salt, digest []byte, valid bool) {
	if len(encoded) > 128 {
		return 0, 0, 0, nil, nil, false
	}
	fields := strings.Split(encoded, "$")
	if len(fields) != 6 || fields[0] != "" || fields[1] != "argon2id" || fields[2] != "v=19" {
		return 0, 0, 0, nil, nil, false
	}
	costs := strings.Split(fields[3], ",")
	if len(costs) != 3 {
		return 0, 0, 0, nil, nil, false
	}
	memory, memoryOK := parseCost(costs[0], "m=", 32768, 65536)
	passes, passesOK := parseCost(costs[1], "t=", 2, 3)
	lanes, lanesOK := parseCost(costs[2], "p=", 1, 4)
	decoder := base64.RawStdEncoding.Strict()
	salt, saltErr := decoder.DecodeString(fields[4])
	digest, digestErr := decoder.DecodeString(fields[5])
	valid = memoryOK && passesOK && lanesOK && saltErr == nil && digestErr == nil &&
		len(salt) == 16 && len(digest) == 32 &&
		decoder.EncodeToString(salt) == fields[4] && decoder.EncodeToString(digest) == fields[5]
	return memory, passes, lanes, salt, digest, valid
}

// Verify compares a password against the stored profile or performs dummy work.
func (Hasher) Verify(ctx context.Context, password, encoded string) (ok, outdated bool, err error) {
	normalized, err := normalizePassword(password)
	if err != nil {
		return false, false, nil
	}
	memory, passes, lanes, salt, digest, valid := parsePHC(encoded)
	if !valid {
		memory, passes, lanes = 65536, 3, 4
		salt, digest = make([]byte, 16), make([]byte, 32)
	}
	actual, err := derive(ctx, normalized, salt, memory, passes, uint8(lanes))
	if err != nil {
		return false, false, fmt.Errorf("verify password: %w", err)
	}
	ok = subtle.ConstantTimeCompare(actual, digest) == 1 && valid
	return ok, ok && (memory != 65536 || passes != 3 || lanes != 4), nil
}
