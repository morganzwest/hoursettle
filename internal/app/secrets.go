package app

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
)

// vault encrypts secrets before they are stored. A nil vault means no key was
// given, so nothing that needs one can be turned on.
type vault struct{ aead cipher.AEAD }

func newVault(key string) (*vault, error) {
	if key == "" {
		return nil, nil
	}
	if len(key) < 32 {
		return nil, errors.New("the secret key must be at least 32 characters")
	}
	derived, err := hkdf.Key(sha256.New, []byte(key), nil, "hoursettle stored secrets", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(derived)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	return &vault{aead}, err
}

// seal encrypts a secret. What it is for is mixed in, so that a stored value
// cannot be moved somewhere else and still open.
func (v *vault) seal(secret, purpose string) []byte {
	return v.aead.Seal(nil, nil, []byte(secret), []byte(purpose))
}

func (v *vault) open(sealed []byte, purpose string) (string, error) {
	if v == nil {
		return "", errNoKey
	}
	plain, err := v.aead.Open(nil, nil, sealed, []byte(purpose))
	if err != nil {
		return "", errors.New("a stored secret could not be decrypted: has HOURSETTLE_SECRET_KEY changed?")
	}
	return string(plain), nil
}

var errNoKey = &Error{Conflict, "This needs HOURSETTLE_SECRET_KEY to be set on the server."}
