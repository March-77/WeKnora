package main

import (
	"context"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fixedResolver map[string][]net.IPAddr

func (r fixedResolver) LookupIPAddr(_ context.Context, host string) ([]net.IPAddr, error) {
	return r[host], nil
}

func TestResolvePublicUsesExactAllowlistAndPublicAddresses(t *testing.T) {
	p, err := newProxy("api.github.com")
	require.NoError(t, err)
	p.resolver = fixedResolver{"api.github.com": {{IP: net.ParseIP("140.82.121.5")}}}
	ip, err := p.resolvePublic(context.Background(), "api.github.com")
	require.NoError(t, err)
	assert.Equal(t, "140.82.121.5", ip.String())
	_, err = p.resolvePublic(context.Background(), "evil.api.github.com")
	assert.ErrorContains(t, err, "not allowlisted")
}

func TestResolvePublicRejectsPrivateAndMixedDNSAnswers(t *testing.T) {
	p, err := newProxy("api.github.com")
	require.NoError(t, err)
	for name, answers := range map[string][]net.IPAddr{
		"private":  {{IP: net.ParseIP("127.0.0.1")}},
		"metadata": {{IP: net.ParseIP("169.254.169.254")}},
		"cgnat":    {{IP: net.ParseIP("100.64.0.2")}},
		"mixed":    {{IP: net.ParseIP("140.82.121.5")}, {IP: net.ParseIP("10.0.0.2")}},
	} {
		t.Run(name, func(t *testing.T) {
			p.resolver = fixedResolver{"api.github.com": answers}
			_, err := p.resolvePublic(context.Background(), "api.github.com")
			assert.ErrorContains(t, err, "non-public")
		})
	}
}

func TestNewProxyRejectsWildcardsAndIPLiteral(t *testing.T) {
	for _, raw := range []string{"", "*.github.com", "127.0.0.1", "localhost", "github.com/path"} {
		_, err := newProxy(raw)
		assert.Error(t, err, raw)
	}
}

func TestSafePublicIPRejectsReservedDocumentationRanges(t *testing.T) {
	assert.False(t, safePublicIP(net.ParseIP("192.0.2.1")))
	assert.False(t, safePublicIP(net.ParseIP("2001:db8::1")))
	assert.True(t, safePublicIP(net.ParseIP("1.1.1.1")))
}
