package keycloak

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"strings"
	"testing"
	"time"
)

func TestAWrongInstallationKeyIsRefused(t *testing.T) {
	for _, key := range []string{"", "secret", strings.Repeat("a", 63), strings.Repeat("a", 62), strings.Repeat("g", 64)} {
		if _, err := newSigner(key, servicePurpose); err == nil {
			t.Errorf("newSigner(%q) = nil, want an error", key)
		} else if key != "" && strings.Contains(err.Error(), key) {
			t.Errorf("error = %v, want it without the key", err)
		}
	}
}

// Another derivation would lock every installation out of its sign-in engine.
func TestTheSigningKeysStayTheSame(t *testing.T) {
	for purpose, want := range map[string]string{servicePurpose: "wIuU0_qNd3g2-7KY", portalPurpose: "5h5YlctRqrhnpvjE"} {
		s, err := newSigner(strings.Repeat("ab", 32), purpose)
		if err != nil {
			t.Fatal(err)
		}
		if s.id != want {
			t.Errorf("key for %s = %s, want %s", purpose, s.id, want)
		}
	}
}

func TestAnAssertionIsSignedAndShort(t *testing.T) {
	s, err := newSigner(strings.Repeat("ab", 32), servicePurpose)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	first, err := s.assertion("me", "there", now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.assertion("me", "there", now)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(first, ".")
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r, v := new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])
	if !ecdsa.Verify(&s.key.PublicKey, sum[:], r, v) {
		t.Error("the signature is wrong")
	}
	content, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims struct {
		Iss, Sub, Aud, Jti string
		Iat, Exp           int64
	}
	if err := json.Unmarshal(content, &claims); err != nil {
		t.Fatal(err)
	}
	if claims.Iss != "me" || claims.Sub != "me" || claims.Aud != "there" || claims.Jti == "" {
		t.Errorf("claims = %+v", claims)
	}
	if claims.Iat != now.Unix() || claims.Exp != now.Unix()+60 {
		t.Errorf("valid from %d to %d, want one minute", claims.Iat, claims.Exp)
	}
	if first == second {
		t.Error("two assertions are the same")
	}
}
