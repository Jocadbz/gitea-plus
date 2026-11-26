package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
)

// TokenVault stores user OAuth access tokens encrypted and bound to an opaque
// session hash. Possession of a session alone is not proof of current identity.
type TokenVault struct {
	DB  *sql.DB
	Key []byte
}

func (v TokenVault) aead() (cipher.AEAD, error) {
	if len(v.Key) != 32 {
		return nil, errors.New("token encryption key must be 32 bytes")
	}
	block, err := aes.NewCipher(v.Key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (v TokenVault) Put(ctx context.Context, sessionToken, accessToken string) error {
	hash, err := tokenHash(sessionToken)
	if err != nil || accessToken == "" {
		return ErrUnauthenticated
	}
	aead, err := v.aead()
	if err != nil {
		return err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return err
	}
	sealed := aead.Seal(nil, nonce, []byte(accessToken), hash[:])
	result, err := v.DB.ExecContext(ctx, `UPDATE sessions SET token_ciphertext=?, token_nonce=? WHERE token_hash=?`, sealed, nonce, hash[:])
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrUnauthenticated
	}
	return nil
}

func (v TokenVault) Get(ctx context.Context, sessionToken string) (string, error) {
	hash, err := tokenHash(sessionToken)
	if err != nil {
		return "", ErrUnauthenticated
	}
	aead, err := v.aead()
	if err != nil {
		return "", err
	}
	var sealed, nonce []byte
	err = v.DB.QueryRowContext(ctx, `SELECT token_ciphertext, token_nonce FROM sessions WHERE token_hash=?`, hash[:]).Scan(&sealed, &nonce)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrUnauthenticated
	}
	if err != nil || len(nonce) != aead.NonceSize() {
		return "", ErrUnauthenticated
	}
	plain, err := aead.Open(nil, nonce, sealed, hash[:])
	if err != nil || len(plain) == 0 {
		return "", ErrUnauthenticated
	}
	return string(plain), nil
}
