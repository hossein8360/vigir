package checker

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/hossein8360/vigir/internal/model"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

var pingSeq atomic.Uint32

type icmpConn interface {
	WriteTo(b []byte, dst net.Addr) (int, error)
	ReadFrom(b []byte) (int, net.Addr, error)
	SetReadDeadline(t time.Time) error
	Close() error
}

var openICMPListener = func(network, address string) (icmpConn, error) {
	return icmp.ListenPacket(network, address)
}

func checkPing(ctx context.Context, m model.Monitor) model.CheckResult {
	res := model.CheckResult{
		MonitorID: m.ID,
		CheckedAt: time.Now().UTC(),
	}

	host := strings.TrimSpace(m.Target)
	if h, _, err := net.SplitHostPort(host); err == nil && h != "" {
		host = h
	}
	if host == "" {
		res.Status = model.StatusDown
		res.Message = "ping target host is required"
		return res
	}

	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		res.Status = model.StatusDown
		res.Message = fmt.Sprintf("resolve %q: %v", host, err)
		return res
	}

	targetIP := ips[0].IP
	isV6 := targetIP.To4() == nil
	network := "udp4"
	bindAddr := "0.0.0.0"
	proto := 1 // ICMPv4
	var reqType icmp.Type = ipv4.ICMPTypeEcho
	var replyType icmp.Type = ipv4.ICMPTypeEchoReply
	if isV6 {
		network = "udp6"
		bindAddr = "::"
		proto = 58 // ICMPv6
		reqType = ipv6.ICMPTypeEchoRequest
		replyType = ipv6.ICMPTypeEchoReply
	}

	conn, err := openICMPListener(network, bindAddr)
	if err != nil {
		res.Status = model.StatusDown
		res.Message = formatPingListenError(err)
		return res
	}
	defer conn.Close()

	count := m.Config.PingCount
	if count <= 0 {
		count = 1
	}
	if count > 5 {
		count = 5
	}

	var totalRTT time.Duration
	var received int
	var lastErr error

	for i := 0; i < count; i++ {
		if ctx.Err() != nil {
			lastErr = ctx.Err()
			break
		}
		rtt, err := sendSingleEcho(ctx, conn, &net.UDPAddr{IP: targetIP}, proto, reqType, replyType)
		if err != nil {
			lastErr = err
			continue
		}
		totalRTT += rtt
		received++
	}

	if received == 0 {
		res.Status = model.StatusDown
		if lastErr != nil {
			res.Message = fmt.Sprintf("ping %s: %v", targetIP.String(), lastErr)
		} else {
			res.Message = fmt.Sprintf("ping %s: request timed out", targetIP.String())
		}
		return res
	}

	avgRTT := totalRTT / time.Duration(received)
	res.LatencyMs = roundLatency(avgRTT)
	res.Status = model.StatusUp
	res.Message = fmt.Sprintf("ICMP reply from %s (%d/%d packets, rtt=%.2fms)",
		targetIP.String(), received, count, res.LatencyMs)
	return res
}

func sendSingleEcho(
	ctx context.Context,
	conn icmpConn,
	dst net.Addr,
	proto int,
	reqType icmp.Type,
	replyType icmp.Type,
) (time.Duration, error) {
	seq := int(pingSeq.Add(1) & 0xffff)
	id := os.Getpid() & 0xffff

	msg := icmp.Message{
		Type: reqType,
		Code: 0,
		Body: &icmp.Echo{
			ID:   id,
			Seq:  seq,
			Data: []byte("vigir-ping"),
		},
	}
	wire, err := msg.Marshal(nil)
	if err != nil {
		return 0, err
	}

	deadline, hasDeadline := ctx.Deadline()
	if !hasDeadline {
		deadline = time.Now().Add(3 * time.Second)
	}
	if err := conn.SetReadDeadline(deadline); err != nil {
		return 0, err
	}

	start := time.Now()
	if _, err := conn.WriteTo(wire, dst); err != nil {
		return 0, err
	}

	buf := make([]byte, 1500)
	for {
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			return 0, err
		}
		parsed, err := icmp.ParseMessage(proto, buf[:n])
		if err != nil {
			continue
		}
		if parsed.Type != replyType {
			continue
		}
		echo, ok := parsed.Body.(*icmp.Echo)
		if ok && echo.Seq == seq {
			return time.Since(start), nil
		}
	}
}

func formatPingListenError(err error) string {
	if isPingPermissionError(err) {
		return fmt.Sprintf(
			"unprivileged ICMP ping disallowed by host kernel (set sysctl net.ipv4.ping_group_range=\"0 2147483647\" or grant CAP_NET_RAW): %v",
			err,
		)
	}
	return fmt.Sprintf("icmp socket error: %v", err)
}

func isPingPermissionError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EPROTONOSUPPORT) {
		return true
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "permission denied") ||
		strings.Contains(lower, "operation not permitted") ||
		strings.Contains(lower, "protocol not supported") ||
		strings.Contains(lower, "socket: access")
}
