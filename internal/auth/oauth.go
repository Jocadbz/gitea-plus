package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"io"
	"net/url"
	"strings"
	"time"
	"unicode"
)

var ErrOAuthState = errors.New("invalid or expired OAuth state")

type OAuthStates struct {
	DB  *sql.DB
	Key []byte
	Now func() time.Time
}

func (s OAuthStates) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// SafeReturnPath intentionally accepts only simple absolute local paths. It
// rejects encoded paths to avoid divergent decoding by proxies and browsers.
func SafeReturnPath(p string) bool {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\%?#") {
		return false
	}
	for _, r := range p {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return false
		}
	}
	for _, segment := range strings.Split(p, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	u, err := url.Parse(p)
	return err == nil && u.Host == "" && u.Scheme == "" && u.Path == p
}

func (s OAuthStates) aead() (cipher.AEAD, error) {
	if len(s.Key) != 32 {
		return nil, errors.New("OAuth state key must be 32 bytes")
	}
	block, err := aes.NewCipher(s.Key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Begin returns the state and PKCE S256 challenge. The caller must place the
// separate binding in an HttpOnly pre-session cookie, not in the authorization
// URL. The caller configures exact, trusted OAuth endpoints and callback.
func (s OAuthStates) Begin(ctx context.Context, binding, returnPath string) (state, challenge string, err error) {
	bindingHash, err := tokenHash(binding)
	if err != nil || !SafeReturnPath(returnPath) {
		return "", "", ErrOAuthState
	}
	aead, err := s.aead()
	if err != nil {
		return "", "", err
	}
	stateBytes, state, err := randomToken()
	if err != nil {
		return "", "", err
	}
	_, verifier, err := randomToken()
	if err != nil {
		return "", "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", "", err
	}
	stateHash := sha256.Sum256(stateBytes)
	ciphertext := aead.Seal(nil, nonce, []byte(verifier), stateHash[:])
	_, err = s.DB.ExecContext(ctx, `INSERT INTO oauth_states(state_hash,binding_hash,verifier_ciphertext,nonce,return_path,expires_at) VALUES(?,?,?,?,?,?)`,
		stateHash[:], bindingHash[:], ciphertext, nonce, returnPath, s.now().Add(10*time.Minute).Unix())
	if err != nil {
		return "", "", err
	}
	challengeHash := sha256.Sum256([]byte(verifier))
	return state, base64.RawURLEncoding.EncodeToString(challengeHash[:]), nil
}

// Consume atomically consumes state even if decryption subsequently fails.
func (s OAuthStates) Consume(ctx context.Context, state, binding string) (verifier, returnPath string, err error) {
	stateHash, err := tokenHash(state)
	if err != nil {
		return "", "", ErrOAuthState
	}
	bindingHash, err := tokenHash(binding)
	if err != nil {
		return "", "", ErrOAuthState
	}
	aead, err := s.aead()
	if err != nil {
		return "", "", err
	}
	var ciphertext, nonce []byte
	err = s.DB.QueryRowContext(ctx, `DELETE FROM oauth_states WHERE state_hash=? AND binding_hash=? AND expires_at>? RETURNING verifier_ciphertext, nonce, return_path`,
		stateHash[:], bindingHash[:], s.now().Unix()).Scan(&ciphertext, &nonce, &returnPath)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrOAuthState
	}
	if err != nil {
		return "", "", err
	}
	if len(nonce) != aead.NonceSize() || !SafeReturnPath(returnPath) {
		return "", "", ErrOAuthState
	}
	plain, err := aead.Open(nil, nonce, ciphertext, stateHash[:])
	if err != nil {
		return "", "", ErrOAuthState
	}
	return string(plain), returnPath, nil
}
