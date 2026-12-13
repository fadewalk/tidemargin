package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

const passwordCost = 12

// HashPassword uses bcrypt with a per-password salt. The cost is deliberately
// high enough to make offline guessing expensive, while staying under ~200ms
// on a small server. The encoded hash carries the cost, so it can be raised
// later without invalidating existing accounts.
func HashPassword(password string) (string, error) {
	if err := ValidatePassword(password); err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), passwordCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

func VerifyPassword(encoded, password string) bool {
	if encoded == "" || password == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(encoded), []byte(password)) == nil
}

func ValidatePassword(password string) error {
	if len(password) < 10 {
		return errors.New("密码至少 10 位")
	}
	if len(password) > 128 {
		return errors.New("密码不能超过 128 位")
	}
	if strings.TrimSpace(password) == "" {
		return errors.New("密码不能为空")
	}
	return nil
}

func randomToken(bytes int) (string, error) {
	buf := make([]byte, bytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// constantTimeEqual is used for opaque values that are compared outside
// bcrypt, e.g. session token lookups before the database query.
func constantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
