package session

import (
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// startTLSRespServer runs a minimal RESP server behind TLS using
// httptest's self-signed certificate (IP SANs 127.0.0.1 / ::1). It answers
// every read with PONG, which is all a PING needs.
func startTLSRespServer(t *testing.T) (host string, port int) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(srv.Close)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	tlsLn := tls.NewListener(ln, srv.TLS)
	go func() {
		for {
			c, err := tlsLn.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, 4096)
				for {
					if _, err := c.Read(buf); err != nil {
						return
					}
					if _, err := c.Write([]byte("+PONG\r\n")); err != nil {
						return
					}
				}
			}(c)
		}
	}()
	t.Cleanup(func() { tlsLn.Close() })

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ = strconv.Atoi(portStr)
	return host, port
}

func TestRedisDialTLS(t *testing.T) {
	host, port := startTLSRespServer(t)

	// skipVerify: the self-signed certificate is accepted and RESP flows
	// over the TLS stream.
	s := NewRedisSession("tls-skip-verify")
	cfg := ConnectionConfig{Host: host, Port: port, RedisUseSSL: true, RedisSkipVerify: true}
	if err := s.Connect(cfg); err != nil {
		t.Fatalf("connect over tls (skip verify): %v", err)
	}
	if err := s.Ping(); err != nil {
		t.Fatalf("ping over tls: %v", err)
	}
	_ = s.Disconnect()

	// Default: verification is ON, so a certificate from an unknown authority
	// must be rejected before any RESP is exchanged.
	s2 := NewRedisSession("tls-verify")
	if err := s2.Connect(ConnectionConfig{Host: host, Port: port, RedisUseSSL: true}); err == nil {
		t.Fatal("connect must fail: certificate is not trusted")
	} else if !strings.Contains(err.Error(), "tls handshake") {
		t.Fatalf("want a tls handshake error, got: %v", err)
	}
}
