// Package auth holds what accounts need that isn't storage: password and
// PIN hashing, session tokens and the one-time setup code (accounts and
// sharing spec, decisions 11–13).
package auth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Passwords and PINs are hashed with PBKDF2-HMAC-SHA256 from the standard
// library, at OWASP's recommended iteration count, as the CineVault Cache
// hashes reviewer passwords. The stored form names its scheme, so a later
// change can rehash at the next sign-in.
const (
	hashScheme     = "pbkdf2-sha256"
	hashIterations = 600_000
	saltBytes      = 16
	keyBytes       = 32

	// MinPasswordLength is the shortest password accepted.
	MinPasswordLength = 12
	// PIN lengths, in digits.
	MinPINLength = 4
	MaxPINLength = 8

	// DeviceSessionLength is how long a signed-in device stays signed in
	// without being used.
	DeviceSessionLength = 30 * 24 * time.Hour
	// ProfileIdle is how long a chosen profile lasts without use; it also
	// ends when the browser closes.
	ProfileIdle = 2 * time.Hour
)

var b64 = base64.RawStdEncoding

// CheckPassword reports why a new password isn't acceptable, if it isn't.
func CheckPassword(pw string) error {
	if utf8.RuneCountInString(pw) < MinPasswordLength {
		return fmt.Errorf("the password must be at least %d characters", MinPasswordLength)
	}
	if len(pw) > 1024 {
		return errors.New("the password is too long")
	}
	return nil
}

// CheckPIN reports why a new PIN isn't acceptable, if it isn't.
func CheckPIN(pin string) error {
	if len(pin) < MinPINLength || len(pin) > MaxPINLength {
		return fmt.Errorf("the PIN must be %d to %d digits", MinPINLength, MaxPINLength)
	}
	for _, r := range pin {
		if r < '0' || r > '9' {
			return errors.New("the PIN must be digits only")
		}
	}
	return nil
}

// Hash returns a storable hash of a secret (a password or a PIN):
// pbkdf2-sha256$iterations$salt$key.
func Hash(secret string) (string, error) {
	salt := make([]byte, saltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, secret, salt, hashIterations, keyBytes)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s$%d$%s$%s", hashScheme, hashIterations, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// Verify reports whether secret matches a hash from Hash. An empty hash
// never matches.
func Verify(hash, secret string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 4 || parts[0] != hashScheme {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < 1 || iter > 10_000_000 {
		return false
	}
	salt, err1 := b64.DecodeString(parts[2])
	want, err2 := b64.DecodeString(parts[3])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, secret, salt, iter, len(want))
	return err == nil && subtle.ConstantTimeCompare(got, want) == 1
}

// DummyHash is checked when an account is unknown, so a failed sign-in
// takes as long whether or not the email exists.
var DummyHash = func() string {
	h, err := Hash("not-a-real-password-for-timing")
	if err != nil {
		panic(err)
	}
	return h
}()

// NewToken returns a random session token for a cookie, and the SHA-256
// stored in its place: the database never holds a usable token.
func NewToken() (token string, sum []byte, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, TokenSum(token), nil
}

// TokenSum is a token's stored form.
func TokenSum(token string) []byte {
	s := sha256.Sum256([]byte(token))
	return s[:]
}

// setupAlphabet leaves out letters and digits that look alike (0/O, 1/I/L).
const setupAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

// NewSetupCode returns a one-time code such as "K7QM-2XRP". While a server
// has no owner, it prints the code in its log, and making the owner account
// needs it: someone else on the network can't claim the server first.
func NewSetupCode() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, 0, 9)
	for i, c := range b {
		if i == 4 {
			out = append(out, '-')
		}
		out = append(out, setupAlphabet[int(c)%len(setupAlphabet)])
	}
	return string(out), nil
}

// SameCode compares a typed setup code with the real one, ignoring case,
// spaces and dashes, in constant time.
func SameCode(typed, code string) bool {
	norm := func(s string) []byte {
		return []byte(strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(s))))
	}
	a, b := norm(typed), norm(code)
	return len(b) > 0 && subtle.ConstantTimeCompare(a, b) == 1
}
