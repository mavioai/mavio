package proxies

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"
	"testing"
)

func TestFailure(t *testing.T) {
	dial := func(err error) error {
		return fmt.Errorf("Get \"https://example.com\": proxyconnect tcp: %w",
			&net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", err)})
	}
	tests := []struct {
		name string
		err  error
		key  string
	}{
		{"refused", dial(syscall.ECONNREFUSED), "serverError.proxy.refused"},
		{"unreachable", dial(syscall.EHOSTUNREACH), "serverError.proxy.unreachable"},
		{"reset", dial(syscall.ECONNRESET), "serverError.proxy.reset"},
		{"timeout", fmt.Errorf("get: %w", context.DeadlineExceeded), "serverError.proxy.timeout"},
		{"dns", &net.DNSError{Err: "no such host", Name: "proxy.invalid", IsNotFound: true}, "serverError.proxy.unknownHost"},
		{"http auth", errors.New("proxyconnect tcp: Proxy Authentication Required"), "serverError.proxy.auth"},
		{"socks auth", errors.New("socks connect tcp 1.2.3.4:1080->example.com:443: username/password authentication failed"), "serverError.proxy.auth"},
		{"eof", errors.New("Get \"https://example.com\": EOF"), "serverError.proxy.reset"},
		{"other", errors.New("something else"), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := failure(tt.err).Key; got != tt.key {
				t.Errorf("failure(%v).Key = %q, want = %q", tt.err, got, tt.key)
			}
		})
	}
	if got := failure(&net.DNSError{Err: "no such host", Name: "proxy.invalid"}).Args["host"]; got != "proxy.invalid" {
		t.Errorf("host = %q, want = %q", got, "proxy.invalid")
	}
}
