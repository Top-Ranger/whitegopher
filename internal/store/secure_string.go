package store

import (
	"crypto/rand"
	"encoding/base32"
	"strings"
)

// GetSecureString returns a string that is random enough that it can be used for passwords, tokens and other secrets.
// If err is not nil, an empty string will be returned which must not be used.
func GetSecureString() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	s := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))[:25]
	return s[0:5] + "-" + s[5:10] + "-" + s[10:15] + "-" + s[15:20] + "-" + s[20:25], nil
}
