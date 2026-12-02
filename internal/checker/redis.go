package checker

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/hossein8360/vigir/internal/model"
)

func checkRedis(ctx context.Context, m model.Monitor) model.CheckResult {
	res := model.CheckResult{
		MonitorID: m.ID,
		CheckedAt: time.Now().UTC(),
	}

	addr := strings.TrimSpace(m.Target)
	if addr == "" {
		res.Status = model.StatusDown
		res.Message = "redis host:port target is required"
		return res
	}
	if !strings.Contains(addr, ":") {
		addr += ":6379"
	}

	dialer := &net.Dialer{}
	start := time.Now()
	var conn net.Conn
	var err error

	if m.Config.RedisTLS {
		verifyTLS := true
		if m.Config.VerifyTLS != nil {
			verifyTLS = *m.Config.VerifyTLS
		}
		tlsDialer := &tls.Dialer{
			NetDialer: dialer,
			Config: &tls.Config{
				InsecureSkipVerify: !verifyTLS, //nolint:gosec // controlled by monitor VerifyTLS option
			},
		}
		conn, err = tlsDialer.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		res.LatencyMs = roundLatency(time.Since(start))
		res.Status = model.StatusDown
		res.Message = fmt.Sprintf("redis connect: %v", err)
		return res
	}
	defer conn.Close()

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	}

	reader := bufio.NewReader(conn)

	if m.Config.RedisPassword != "" {
		var authErr error
		if m.Config.RedisUsername != "" {
			authErr = writeRESP(conn, "AUTH", m.Config.RedisUsername, m.Config.RedisPassword)
		} else {
			authErr = writeRESP(conn, "AUTH", m.Config.RedisPassword)
		}
		if authErr != nil {
			res.LatencyMs = roundLatency(time.Since(start))
			res.Status = model.StatusDown
			res.Message = fmt.Sprintf("redis AUTH write: %v", authErr)
			return res
		}
		prefix, reply, err := readRESPLine(reader)
		if err != nil {
			res.LatencyMs = roundLatency(time.Since(start))
			res.Status = model.StatusDown
			res.Message = fmt.Sprintf("redis AUTH read: %v", err)
			return res
		}
		if prefix != '+' || strings.ToUpper(reply) != "OK" {
			res.LatencyMs = roundLatency(time.Since(start))
			res.Status = model.StatusDown
			res.Message = fmt.Sprintf("redis AUTH failed: %c%s", prefix, reply)
			return res
		}
	}

	if err := writeRESP(conn, "PING"); err != nil {
		res.LatencyMs = roundLatency(time.Since(start))
		res.Status = model.StatusDown
		res.Message = fmt.Sprintf("redis PING write: %v", err)
		return res
	}

	prefix, reply, err := readRESPLine(reader)
	res.LatencyMs = roundLatency(time.Since(start))
	if err != nil {
		res.Status = model.StatusDown
		res.Message = fmt.Sprintf("redis PING read: %v", err)
		return res
	}
	if prefix != '+' || strings.ToUpper(reply) != "PONG" {
		res.Status = model.StatusDown
		res.Message = fmt.Sprintf("unexpected redis reply: %c%s", prefix, reply)
		return res
	}

	res.Status = model.StatusUp
	res.Message = "+PONG"
	return res
}

func writeRESP(w io.Writer, args ...string) error {
	var buf bytes.Buffer
	buf.WriteByte('*')
	buf.WriteString(strconv.Itoa(len(args)))
	buf.WriteString("\r\n")
	for _, a := range args {
		buf.WriteByte('$')
		buf.WriteString(strconv.Itoa(len(a)))
		buf.WriteString("\r\n")
		buf.WriteString(a)
		buf.WriteString("\r\n")
	}
	_, err := w.Write(buf.Bytes())
	return err
}

func readRESPLine(r *bufio.Reader) (byte, string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return 0, "", err
	}
	line = strings.TrimRight(line, "\r\n")
	if len(line) == 0 {
		return 0, "", fmt.Errorf("empty RESP reply")
	}
	return line[0], line[1:], nil
}
