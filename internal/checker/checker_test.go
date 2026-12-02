package checker

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hossein8360/vigir/internal/model"
)

func TestHTTPCheckerAssertionsAndRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/json":
			if r.Header.Get("X-Custom") != "vigir" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"service":{"status":"ok"}}`))
		case "/redirect":
			http.Redirect(w, r, "/json", http.StatusFound)
		default:
			_, _ = w.Write([]byte("healthy-service"))
		}
	}))
	defer srv.Close()

	ctx := context.Background()

	// JSON path + custom header + status range
	res := Run(ctx, model.Monitor{
		ID:             1,
		Type:           model.MonitorTypeHTTP,
		Target:         srv.URL + "/json",
		TimeoutSeconds: 5,
		Config: model.MonitorConfig{
			Method:         "POST",
			Headers:        map[string]string{"X-Custom": "vigir"},
			ExpectedStatus: "200-204",
			AssertType:     "json",
			AssertTarget:   "service.status",
			AssertValue:    "ok",
		},
	})
	if res.Status != model.StatusUp {
		t.Fatalf("expected UP, got %s (%s)", res.Status, res.Message)
	}

	// Substring assertion failure
	resFail := Run(ctx, model.Monitor{
		ID:             2,
		Type:           model.MonitorTypeHTTP,
		Target:         srv.URL + "/",
		TimeoutSeconds: 5,
		Config: model.MonitorConfig{
			AssertType:   "substring",
			AssertTarget: "missing-token",
		},
	})
	if resFail.Status != model.StatusDown {
		t.Fatalf("expected DOWN on missing substring, got %s", resFail.Status)
	}

	// Disable redirects -> observes 302
	noFollow := false
	resNoRedirect := Run(ctx, model.Monitor{
		ID:             3,
		Type:           model.MonitorTypeHTTP,
		Target:         srv.URL + "/redirect",
		TimeoutSeconds: 5,
		Config: model.MonitorConfig{
			FollowRedirects: &noFollow,
			ExpectedStatus:  "302",
		},
	})
	if resNoRedirect.Status != model.StatusUp || resNoRedirect.StatusCode != http.StatusFound {
		t.Fatalf("expected UP with 302, got %+v", resNoRedirect)
	}
}

func TestHTTPSCertificateInspection(t *testing.T) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	expires := time.Now().UTC().Add(10 * 24 * time.Hour)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "vigir.local"},
		Issuer:       pkix.Name{CommonName: "vigir-ca"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     expires,
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	srv.TLS = &tls.Config{
		Certificates: []tls.Certificate{{
			Certificate: [][]byte{der},
			PrivateKey:  priv,
		}},
	}
	srv.StartTLS()
	defer srv.Close()

	skipVerify := false
	res := Run(context.Background(), model.Monitor{
		ID:             10,
		Type:           model.MonitorTypeHTTP,
		Target:         srv.URL,
		TimeoutSeconds: 5,
		Config: model.MonitorConfig{
			VerifyTLS: &skipVerify,
		},
	})
	if res.Status != model.StatusDegraded {
		t.Fatalf("expected DEGRADED for 10d expiring cert, got %s (%s)", res.Status, res.Message)
	}
	if res.SSLDaysRemaining == nil || *res.SSLDaysRemaining > 10 || *res.SSLDaysRemaining < 8 {
		t.Fatalf("unexpected ssl days remaining: %v", res.SSLDaysRemaining)
	}
	if res.SSLSubject != "vigir.local" {
		t.Fatalf("unexpected ssl subject %q", res.SSLSubject)
	}
}

func TestTCPChecker(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	res := Run(context.Background(), model.Monitor{
		ID:             20,
		Type:           model.MonitorTypeTCP,
		Target:         ln.Addr().String(),
		TimeoutSeconds: 3,
	})
	if res.Status != model.StatusUp {
		t.Fatalf("expected TCP UP, got %s (%s)", res.Status, res.Message)
	}
}

func TestDNSChecker(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()

	// Minimal authoritative UDP DNS responder returning A record 93.184.216.34
	go func() {
		buf := make([]byte, 512)
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil || n < 12 {
				return
			}
			// Locate end of Question section (QNAME ends at 0x00, followed by 4 bytes QTYPE+QCLASS)
			qEnd := 12
			for qEnd < n && buf[qEnd] != 0 {
				qEnd += int(buf[qEnd]) + 1
			}
			qEnd += 5 // null terminator + QTYPE(2) + QCLASS(2)
			if qEnd > n {
				continue
			}

			resp := make([]byte, 0, qEnd+16)
			resp = append(resp, buf[0], buf[1]) // Transaction ID
			resp = append(resp, 0x81, 0x80)     // Standard response, no error
			resp = append(resp, 0x00, 0x01)     // QDCOUNT = 1
			resp = append(resp, 0x00, 0x01)     // ANCOUNT = 1
			resp = append(resp, 0x00, 0x00)     // NSCOUNT
			resp = append(resp, 0x00, 0x00)     // ARCOUNT
			resp = append(resp, buf[12:qEnd]...) // Question section only

			// Answer pointing to offset 0x0c, type A (1), class IN (1), TTL 60, RDLEN 4, IP 93.184.216.34
			ans := make([]byte, 16)
			binary.BigEndian.PutUint16(ans[0:2], 0xc00c)
			binary.BigEndian.PutUint16(ans[2:4], 1)
			binary.BigEndian.PutUint16(ans[4:6], 1)
			binary.BigEndian.PutUint32(ans[6:10], 60)
			binary.BigEndian.PutUint16(ans[10:12], 4)
			copy(ans[12:16], []byte{93, 184, 216, 34})
			resp = append(resp, ans...)

			_, _ = pc.WriteTo(resp, addr)
		}
	}()

	res := Run(context.Background(), model.Monitor{
		ID:             30,
		Type:           model.MonitorTypeDNS,
		Target:         "example.com",
		TimeoutSeconds: 3,
		Config: model.MonitorConfig{
			DNSRecordType: "A",
			DNSResolver:   pc.LocalAddr().String(),
			DNSExpected:   "93.184.216.34",
		},
	})
	if res.Status != model.StatusUp {
		t.Fatalf("expected DNS UP, got %s (%s)", res.Status, res.Message)
	}
}
