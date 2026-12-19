package client

// media_transient_test.go: DNS and TLS certificate errors are not network blips (docs/media-api.md
// SB9): retrying them cannot help, and a certificate error may be an attack.

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIsTransientSkipsDNSAndCertificates(t *testing.T) {
	wrap := func(err error) error { return &url.Error{Op: "Get", URL: "https://broker", Err: err} }
	require.True(t, IsTransient(wrap(io.ErrUnexpectedEOF)))
	require.True(t, IsTransient(wrap(&net.OpError{Op: "dial", Err: errors.New("connection refused")})))
	// RR9 (re-review 2026-12-13): a resolver that timed out is a blip; only "not found" is final.
	require.True(t, IsTransient(wrap(&net.DNSError{Err: "i/o timeout", Name: "broker", IsTimeout: true})))
	require.True(t, IsTransient(wrap(&net.DNSError{Err: "server misbehaving", Name: "broker", IsTemporary: true})))
	for name, err := range map[string]error{
		"no such host":        &net.DNSError{Err: "no such host", Name: "broker", IsNotFound: true},
		"an unknown CA":       x509.UnknownAuthorityError{},
		"a wrong hostname":    x509.HostnameError{Host: "broker"},
		"an expired cert":     x509.CertificateInvalidError{Reason: x509.Expired},
		"a verification fail": &tls.CertificateVerificationError{Err: errors.New("bad")},
	} {
		require.False(t, IsTransient(wrap(err)), name)
	}
}
