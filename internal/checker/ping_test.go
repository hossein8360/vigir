package checker

import (
	"context"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hossein8360/vigir/internal/model"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

type mockICMPConn struct {
	sentWire []byte
	readOnce bool
	readErr  error
}

func (m *mockICMPConn) WriteTo(b []byte, _ net.Addr) (int, error) {
	m.sentWire = append([]byte(nil), b...)
	return len(b), nil
}

func (m *mockICMPConn) ReadFrom(b []byte) (int, net.Addr, error) {
	if m.readErr != nil {
		return 0, nil, m.readErr
	}
	if m.readOnce {
		return 0, nil, os.ErrDeadlineExceeded
	}
	m.readOnce = true

	req, err := icmp.ParseMessage(1, m.sentWire)
	if err != nil {
		return 0, nil, err
	}
	echo := req.Body.(*icmp.Echo)
	reply := icmp.Message{
		Type: ipv4.ICMPTypeEchoReply,
		Code: 0,
		Body: &icmp.Echo{
			ID:   echo.ID,
			Seq:  echo.Seq,
			Data: echo.Data,
		},
	}
	wire, err := reply.Marshal(nil)
	if err != nil {
		return 0, nil, err
	}
	copy(b, wire)
	return len(wire), &net.UDPAddr{IP: net.ParseIP("127.0.0.1")}, nil
}

func (m *mockICMPConn) SetReadDeadline(time.Time) error { return nil }
func (m *mockICMPConn) Close() error                    { return nil }

func TestPingCheckerSuccessAndFallbackDiagnostics(t *testing.T) {
	orig := openICMPListener
	t.Cleanup(func() { openICMPListener = orig })

	// 1. Successful unprivileged ICMP echo reply
	openICMPListener = func(_, _ string) (icmpConn, error) {
		return &mockICMPConn{}, nil
	}
	res := Run(context.Background(), model.Monitor{
		ID:             40,
		Type:           model.MonitorTypePing,
		Target:         "127.0.0.1",
		TimeoutSeconds: 2,
		Config:         model.MonitorConfig{PingCount: 1},
	})
	if res.Status != model.StatusUp {
		t.Fatalf("expected ping UP, got %s (%s)", res.Status, res.Message)
	}

	// 2. Host kernel disallows unprivileged ping -> clear diagnostic message
	openICMPListener = func(_, _ string) (icmpConn, error) {
		return nil, os.ErrPermission
	}
	resPerm := Run(context.Background(), model.Monitor{
		ID:             41,
		Type:           model.MonitorTypePing,
		Target:         "127.0.0.1",
		TimeoutSeconds: 2,
	})
	if resPerm.Status != model.StatusDown {
		t.Fatalf("expected ping DOWN on permission error, got %s", resPerm.Status)
	}
	if !strings.Contains(resPerm.Message, "net.ipv4.ping_group_range") {
		t.Fatalf("expected diagnostic ping_group_range hint, got %q", resPerm.Message)
	}
}
