package adminauth

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPasswordHash(t *testing.T) {
	ctx := context.Background()
	const pw = "Верный пароль 42!"
	h, err := HashPassword(ctx, pw)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$"))
	require.NotContains(t, h, pw)
	h2, err := HashPassword(ctx, pw)
	require.NoError(t, err)
	require.NotEqual(t, h, h2, "every hash has its own salt")

	ok, outdated, err := VerifyPassword(ctx, h, pw)
	require.NoError(t, err)
	require.True(t, ok)
	require.False(t, outdated)
	ok, _, err = VerifyPassword(ctx, h, pw+" ")
	require.NoError(t, err)
	require.False(t, ok)

	// the hash of unknown logins costs the same and matches nothing
	ok, outdated, err = VerifyPassword(ctx, dummyHash, pw)
	require.NoError(t, err)
	require.False(t, ok)
	require.False(t, outdated, "same parameters, same time")

	for _, bad := range []string{"", "plain", "$2a$10$abc", "$argon2id$v=19$m=19456,t=0,p=1$AAAA$AAAA", "$argon2id$v=19$m=99999999,t=2,p=1$AAAA$AAAA"} {
		_, _, err := VerifyPassword(ctx, bad, pw)
		require.Error(t, err, bad)
	}
}

func TestPasswordPolicy(t *testing.T) {
	for pw, ok := range map[string]bool{
		"short":                        false,
		"aaaaaaaaaaaaaaaa":             false,
		"xx-Operator1-longer":          false, // contains the login
		"KaspiGoods-2026!":             false,
		strings.Repeat("abcdef1", 60):  false,
		"bad\xff\xfeutf8-long-enough!": false,
		"correct horse battery":        true,
		"қазақша құпиясөз":             true,
	} {
		err := CheckPassword("operator1", pw)
		if ok {
			require.NoError(t, err, pw)
		} else {
			require.ErrorIs(t, err, ErrWeakPassword, pw)
		}
	}
}

func TestIPKeyAndCSRF(t *testing.T) {
	for ip, key := range map[string]string{"203.0.113.7": "203.0.113.7", "::ffff:203.0.113.7": "203.0.113.7",
		"2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64", "": "unknown", "x": "unknown"} {
		require.Equal(t, key, Origin{IP: ip}.ipKey(), ip)
	}
	require.NotEqual(t, CSRF("a"), CSRF("b"))
	require.NotContains(t, CSRF("secret"), "secret")
	require.Len(t, Origin{UserAgent: strings.Repeat("я", 400)}.agent(), maxUserAgentBytes)
}
