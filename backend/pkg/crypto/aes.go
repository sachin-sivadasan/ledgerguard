package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
)

// AESEncryptor provides AES-256-GCM encryption and decryption.
type AESEncryptor struct {
	gcm cipher.AEAD
}

// NewAESEncryptor creates a new AES-256-GCM encryptor.
// Key must be exactly 32 bytes (256 bits).
func NewAESEncryptor(key []byte) (*AESEncryptor, error) {
	if len(key) != 32 {
		return nil, errors.New("key must be 32 bytes for AES-256")
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("failed to create cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("failed to create GCM: %w", err)
	}

	return &AESEncryptor{gcm: gcm}, nil
}

// Encrypt encrypts plaintext using AES-256-GCM.
// Returns nonce prepended to ciphertext.
func (e *AESEncryptor) Encrypt(plaintext []byte) ([]byte, error) {
	nonce := make([]byte, e.gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("failed to generate nonce: %w", err)
	}

	ciphertext := e.gcm.Seal(nonce, nonce, plaintext, nil)
	return ciphertext, nil
}

// Decrypt decrypts ciphertext using AES-256-GCM.
// Expects nonce prepended to ciphertext.
func (e *AESEncryptor) Decrypt(ciphertext []byte) ([]byte, error) {
	nonceSize := e.gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		return nil, errors.New("ciphertext too short")
	}

	nonce, ciphertext := ciphertext[:nonceSize], ciphertext[nonceSize:]
	plaintext, err := e.gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		// GCM authenticates, so a wrong key and a corrupt ciphertext are
		// indistinguishable here by construction — and the caller's symptom is
		// "every sync fails", which points nowhere near the key. The one way
		// this happens in practice is restoring a database dump and then
		// generating a fresh ENCRYPTION_MASTER_KEY: the rows survive and
		// become permanently unreadable, with no rotation path (F87).
		return nil, fmt.Errorf("failed to decrypt — the ENCRYPTION_MASTER_KEY does not match the key this data was encrypted with "+
			"(this is what happens when a database is restored and a fresh key is generated; see docs/DISASTER_RECOVERY.md §2), "+
			"or the ciphertext is corrupt — GCM cannot tell these apart: %w", err)
	}

	return plaintext, nil
}
