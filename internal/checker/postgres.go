package checker

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hossein8360/vigir/internal/model"
	"github.com/jackc/pgx/v5"
)

func checkPostgres(ctx context.Context, m model.Monitor) model.CheckResult {
	res := model.CheckResult{
		MonitorID: m.ID,
		CheckedAt: time.Now().UTC(),
	}

	host := strings.TrimSpace(m.Config.PGHost)
	port := m.Config.PGPort
	dbName := strings.TrimSpace(m.Config.PGDatabase)
	user := strings.TrimSpace(m.Config.PGUser)
	password := m.Config.PGPassword
	sslMode := strings.TrimSpace(m.Config.PGSSLMode)

	// Allow host:port or host:port/db in m.Target as fallback when PGHost is omitted.
	if host == "" && m.Target != "" {
		rawTarget := strings.TrimSpace(m.Target)
		hostPart, dbPart, hasSlash := strings.Cut(rawTarget, "/")
		if hasSlash && dbName == "" {
			dbName = dbPart
		}
		if h, pStr, err := net.SplitHostPort(hostPart); err == nil {
			host = h
			if port == 0 {
				if p, convErr := strconv.Atoi(pStr); convErr == nil {
					port = p
				}
			}
		} else {
			host = hostPart
		}
	}

	if host == "" {
		res.Status = model.StatusDown
		res.Message = "postgres host is required"
		return res
	}
	if port <= 0 {
		port = 5432
	}
	if dbName == "" {
		dbName = "postgres"
	}
	if user == "" {
		user = "postgres"
	}
	if sslMode == "" {
		sslMode = "prefer"
	}

	q := url.Values{}
	q.Set("sslmode", sslMode)
	u := &url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, password),
		Host:     net.JoinHostPort(host, strconv.Itoa(port)),
		Path:     "/" + dbName,
		RawQuery: q.Encode(),
	}

	cfg, err := pgx.ParseConfig(u.String())
	if err != nil {
		res.Status = model.StatusDown
		res.Message = fmt.Sprintf("postgres config: %v", err)
		return res
	}

	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		res.Status = model.StatusDown
		res.Message = fmt.Sprintf("postgres connect: %v", err)
		return res
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()

	start := time.Now()
	var one int
	err = conn.QueryRow(ctx, "SELECT 1").Scan(&one)
	res.LatencyMs = roundLatency(time.Since(start))
	if err != nil {
		res.Status = model.StatusDown
		res.Message = fmt.Sprintf("postgres query: %v", err)
		return res
	}
	if one != 1 {
		res.Status = model.StatusDown
		res.Message = fmt.Sprintf("unexpected SELECT 1 result: %d", one)
		return res
	}

	res.Status = model.StatusUp
	res.Message = fmt.Sprintf("SELECT 1 OK (%s:%d/%s)", host, port, dbName)
	return res
}
