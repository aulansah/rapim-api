package token

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const secret = "a-test-secret-with-enough-length-0123456789"

func TestAccessRoundTrip(t *testing.T) {
	m := NewManager(secret, time.Minute)
	id := uuid.New()
	raw, _, err := m.IssueAccess(id, "admin")
	require.NoError(t, err)
	c, err := m.ParseAccess(raw)
	require.NoError(t, err)
	require.Equal(t, id.String(), c.Subject)
	require.Equal(t, "admin", c.Role)
}

func TestRejectsBadTokens(t *testing.T) {
	m := NewManager(secret, time.Minute)
	good, _, _ := m.IssueAccess(uuid.New(), "attendee")

	other := NewManager("another-secret-another-secret-another!", time.Minute)
	wrongKey, _, _ := other.IssueAccess(uuid.New(), "attendee")

	expired := NewManager(secret, -time.Minute)
	old, _, _ := expired.IssueAccess(uuid.New(), "attendee")

	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, Claims{Role: "admin",
		RegisteredClaims: jwt.RegisteredClaims{Subject: uuid.NewString(), Issuer: "rapim-api",
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString(jwt.UnsafeAllowNoneSignatureType)

	hs512, _ := jwt.NewWithClaims(jwt.SigningMethodHS512, Claims{
		RegisteredClaims: jwt.RegisteredClaims{Subject: uuid.NewString(), Issuer: "rapim-api",
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}}).SignedString([]byte(secret))

	for name, tok := range map[string]string{
		"garbage": "abc", "empty": "", "wrong key": wrongKey, "expired": old,
		"alg none": none, "different HMAC alg": hs512, "tampered": good[:len(good)-2] + "xx",
	} {
		_, err := m.ParseAccess(tok)
		require.ErrorIs(t, err, ErrInvalid, name)
	}
}

func TestRefreshTokens(t *testing.T) {
	r1, h1, err := NewRefresh()
	require.NoError(t, err)
	r2, _, _ := NewRefresh()
	require.NotEqual(t, r1, r2)
	require.Equal(t, h1, Hash(r1))
	require.NotContains(t, h1, r1)
	require.Len(t, h1, 64)
}
