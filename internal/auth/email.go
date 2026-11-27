package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"strings"
)

// EmailHash allows exact matching without storing an address in plaintext.
// The key is kept outside SQLite; changing it invalidates saved matches.
func EmailHash(key []byte, email string) []byte {
	email = strings.ToLower(strings.TrimSpace(email))
	if len(key) != 32 || email == "" {
		return nil
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte("gitea-plus-author-email-v1\x00" + email))
	return mac.Sum(nil)
}
