package auth

import (
	"errors"

	"golang.org/x/crypto/bcrypt"
)

// bcrypt only uses the first 72 bytes of input; longer passwords are
// rejected at validation time so users aren't misled about their strength.
const (
	MinPasswordLen = 8
	MaxPasswordLen = 72
	bcryptCost     = 12
)

// HashPassword returns a bcrypt hash of password.
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// CheckPassword reports whether password matches hash. It returns false
// for any error so callers can't accidentally treat errors as success.
func CheckPassword(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}

// ErrPasswordLength is returned by ValidatePassword.
var ErrPasswordLength = errors.New("password must be 8 to 72 bytes")

// ValidatePassword checks the length rules above.
func ValidatePassword(password string) error {
	if len(password) < MinPasswordLen || len(password) > MaxPasswordLen {
		return ErrPasswordLength
	}
	return nil
}
