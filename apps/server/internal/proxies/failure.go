package proxies

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"strings"
	"syscall"

	"github.com/mavioai/mavio/libs/core"
)

// failure names why a request through a proxy failed with a string people
// read (serverError.proxy.*); the zero Text when it is none of those, for
// the error's own message.
func failure(err error) core.Text {
	var (
		dns     *net.DNSError
		netErr  net.Error
		unknown x509.UnknownAuthorityError
		invalid x509.CertificateInvalidError
		host    x509.HostnameError
		verify  *tls.CertificateVerificationError
	)
	msg := err.Error()
	switch {
	case strings.Contains(msg, "Proxy Authentication Required"), strings.Contains(msg, "authentication failed"):
		return core.NewText("serverError.proxy.auth")
	case errors.As(err, &dns):
		return core.NewText("serverError.proxy.unknownHost", "host", dns.Name)
	case errors.Is(err, syscall.ECONNREFUSED):
		return core.NewText("serverError.proxy.refused")
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return core.NewText("serverError.proxy.unreachable")
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return core.NewText("serverError.proxy.timeout")
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, net.ErrClosed), strings.HasSuffix(msg, "EOF"):
		return core.NewText("serverError.proxy.reset")
	case errors.As(err, &verify), errors.As(err, &unknown), errors.As(err, &invalid), errors.As(err, &host):
		return core.NewText("serverError.proxy.certificate")
	}
	return core.Text{}
}
