// Package adminauth manages administrator accounts: Argon2id passwords, server-side sessions, login throttling and
// the authentication log. API tokens of integrations live in apiauth.
package adminauth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Argon2id parameters (OWASP: 19 MiB, 2 passes, 1 lane). The API container has a small memory limit, so at most
// two hashes are computed at a time.
const (
	argonTime    = 2
	argonMemory  = 19 * 1024 // KiB
	argonThreads = 1
	saltLen      = 16
	keyLen       = 32

	minPassword      = 12  // characters
	maxPasswordBytes = 256 // hashing cost does not depend on the input size
)

var hashSlots = make(chan struct{}, 2)

// ErrWeakPassword explains why a new password is refused.
var ErrWeakPassword = errors.New("weak password")

var b64 = base64.RawStdEncoding

func derive(ctx context.Context, password string, salt []byte, time, memory uint32, threads uint8) ([]byte, error) {
	select {
	case hashSlots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-hashSlots }()
	return argon2.IDKey([]byte(password), salt, time, memory, threads, keyLen), nil
}

// HashPassword returns a PHC string: $argon2id$v=19$m=19456,t=2,p=1$salt$hash.
func HashPassword(ctx context.Context, password string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := derive(ctx, password, salt, argonTime, argonMemory, argonThreads)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads,
		b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// VerifyPassword checks a password in constant time. outdated: the hash uses other parameters and should be renewed.
func VerifyPassword(ctx context.Context, hash, password string) (ok, outdated bool, err error) {
	parts := strings.Split(hash, "$")
	var version int
	var time, memory uint32
	var threads uint8
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, false, errors.New("unknown password hash format")
	}
	if _, err = fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, false, errors.New("unknown argon2 version")
	}
	if _, err = fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &time, &threads); err != nil || time < 1 || threads < 1 || memory > 1<<18 {
		return false, false, errors.New("invalid argon2 parameters")
	}
	salt, err1 := b64.DecodeString(parts[4])
	want, err2 := b64.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) != keyLen {
		return false, false, errors.New("invalid password hash")
	}
	got, err := derive(ctx, password, salt, time, memory, threads)
	if err != nil {
		return false, false, err
	}
	return subtle.ConstantTimeCompare(got, want) == 1,
		time != argonTime || memory != argonMemory || threads != argonThreads, nil
}

// CheckPassword applies the policy to a new password.
func CheckPassword(login, password string) error {
	distinct := map[rune]bool{}
	for _, r := range password {
		distinct[r] = true
	}
	switch low := strings.ToLower(password); {
	case !utf8.ValidString(password):
		return fmt.Errorf("%w: not valid UTF-8", ErrWeakPassword)
	case utf8.RuneCountInString(password) < minPassword:
		return fmt.Errorf("%w: at least %d characters are required", ErrWeakPassword, minPassword)
	case len(password) > maxPasswordBytes:
		return fmt.Errorf("%w: at most %d bytes are allowed", ErrWeakPassword, maxPasswordBytes)
	case len(distinct) < 6:
		return fmt.Errorf("%w: too few different characters", ErrWeakPassword)
	case login != "" && strings.Contains(low, strings.ToLower(login)), strings.Contains(low, "kaspigoods"):
		return fmt.Errorf("%w: it must not contain the login or the project name", ErrWeakPassword)
	}
	return nil
}
