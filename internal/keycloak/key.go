package keycloak

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"time"

	"github.com/aafeher/gopura/internal/secret"
)

// What the keys are for. Another text is another key, and locks every installation out of its sign-in engine.
const (
	servicePurpose = "gopura/keycloak/service-account/es256/1"
	portalPurpose  = "gopura/keycloak/portal/es256/1"
)

// signer proves to the engine who the portal is, with private_key_jwt and ES256.
type signer struct {
	key *ecdsa.PrivateKey
	// jwk is the public half, id its name.
	jwk object
	id  string
}

// newSigner derives the signing key from the key of the installation, so that there is only one secret to keep.
func newSigner(installationKey, purpose string) (*signer, error) {
	// A private key is a number from 1 to n-1. FIPS 186-5, A.2.1: 128 bits more than needed, so that the remainder
	// prefers no number.
	material, err := secret.Derive(installationKey, purpose, 48)
	if err != nil {
		return nil, fmt.Errorf("derive the signing key: %w", err)
	}
	limit := new(big.Int).Sub(elliptic.P256().Params().N, big.NewInt(1))
	number := new(big.Int).SetBytes(material)
	number.Add(number.Mod(number, limit), big.NewInt(1))
	key, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), number.FillBytes(make([]byte, 32)))
	if err != nil {
		return nil, fmt.Errorf("derive the signing key: %w", err)
	}
	// 0x04, then both coordinates.
	point, err := key.PublicKey.Bytes()
	if err != nil {
		return nil, fmt.Errorf("derive the signing key: %w", err)
	}
	sum := sha256.Sum256(point)
	id := encode(sum[:12])
	return &signer{key: key, id: id, jwk: object{
		"kty": "EC", "crv": "P-256", "use": "sig", "alg": "ES256", "kid": id,
		"x": encode(point[1:33]), "y": encode(point[33:]),
	}}, nil
}

// keys is the public half as the engine wants it.
func (s *signer) keys() (string, error) {
	content, err := json.Marshal(object{"keys": []object{s.jwk}})
	return string(content), err
}

func encode(content []byte) string { return base64.RawURLEncoding.EncodeToString(content) }

// assertion is a signed statement that name signs in at the audience. It is valid for a minute, and only once.
func (s *signer) assertion(name, audience string, now time.Time) (string, error) {
	header, err := json.Marshal(object{"alg": "ES256", "typ": "JWT", "kid": s.id})
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(object{
		"iss": name, "sub": name, "aud": audience, "jti": rand.Text(),
		"iat": now.Unix(), "exp": now.Add(time.Minute).Unix(),
	})
	if err != nil {
		return "", err
	}
	text := encode(header) + "." + encode(claims)
	sum := sha256.Sum256([]byte(text))
	r, sig, err := ecdsa.Sign(rand.Reader, s.key, sum[:])
	if err != nil {
		return "", fmt.Errorf("sign in at the sign-in engine: %w", err)
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	sig.FillBytes(signature[32:])
	return text + "." + encode(signature), nil
}
