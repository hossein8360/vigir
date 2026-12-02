package checker

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/hossein8360/vigir/internal/model"
)

func TestDockerCheckerUnixSocket(t *testing.T) {
	sockPath := filepath.Join(t.TempDir(), "docker.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix socket: %v", err)
	}
	defer func() {
		_ = ln.Close()
		_ = os.Remove(sockPath)
	}()

	mux := http.NewServeMux()
	mux.HandleFunc("/containers/healthy-app/json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Name": "/healthy-app",
			"State": map[string]any{
				"Status":  "running",
				"Running": true,
				"Health": map[string]any{
					"Status": "healthy",
				},
			},
		})
	})
	mux.HandleFunc("/containers/starting-app/json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Name": "/starting-app",
			"State": map[string]any{
				"Status":  "running",
				"Running": true,
				"Health": map[string]any{
					"Status": "starting",
				},
			},
		})
	})
	mux.HandleFunc("/containers/unhealthy-app/json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Name": "/unhealthy-app",
			"State": map[string]any{
				"Status":   "running",
				"Running":  true,
				"ExitCode": 0,
				"Health": map[string]any{
					"Status": "unhealthy",
					"Log": []map[string]any{
						{"ExitCode": 1, "Output": "curl: (7) Failed to connect"},
					},
				},
			},
		})
	})
	mux.HandleFunc("/containers/stopped-app/json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Name": "/stopped-app",
			"State": map[string]any{
				"Status":   "exited",
				"Running":  false,
				"ExitCode": 137,
			},
		})
	})

	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	opts := Options{DockerHost: "unix://" + sockPath}
	ctx := context.Background()

	cases := []struct {
		target string
		status model.MonitorStatus
		substr string
	}{
		{"healthy-app", model.StatusUp, "healthy"},
		{"starting-app", model.StatusDegraded, "starting"},
		{"unhealthy-app", model.StatusDown, "Failed to connect"},
		{"stopped-app", model.StatusDown, "exit_code=137"},
		{"missing-app", model.StatusDown, "not found"},
	}

	for _, tc := range cases {
		res := RunWithOptions(ctx, model.Monitor{
			ID:             1,
			Type:           model.MonitorTypeDocker,
			Target:         tc.target,
			TimeoutSeconds: 3,
		}, opts)
		if res.Status != tc.status {
			t.Fatalf("container %s: expected status %s, got %s (%s)", tc.target, tc.status, res.Status, res.Message)
		}
		if !strings.Contains(res.Message, tc.substr) {
			t.Fatalf("container %s: expected message to contain %q, got %q", tc.target, tc.substr, res.Message)
		}
	}
}

func TestRedisRESPChecker(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go handleMockRedisConn(conn)
		}
	}()

	ctx := context.Background()
	addr := ln.Addr().String()

	// 1. Redis 6+ ACL user + password
	resACL := Run(ctx, model.Monitor{
		ID:             2,
		Type:           model.MonitorTypeRedis,
		Target:         addr,
		TimeoutSeconds: 3,
		Config: model.MonitorConfig{
			RedisUsername: "vigir",
			RedisPassword: "secret",
		},
	})
	if resACL.Status != model.StatusUp || resACL.Message != "+PONG" {
		t.Fatalf("expected Redis ACL UP, got %+v", resACL)
	}

	// 2. Legacy password-only AUTH
	resLegacy := Run(ctx, model.Monitor{
		ID:             3,
		Type:           model.MonitorTypeRedis,
		Target:         addr,
		TimeoutSeconds: 3,
		Config: model.MonitorConfig{
			RedisPassword: "secret",
		},
	})
	if resLegacy.Status != model.StatusUp {
		t.Fatalf("expected Redis legacy AUTH UP, got %+v", resLegacy)
	}

	// 3. Invalid password -> DOWN
	resBad := Run(ctx, model.Monitor{
		ID:             4,
		Type:           model.MonitorTypeRedis,
		Target:         addr,
		TimeoutSeconds: 3,
		Config: model.MonitorConfig{
			RedisPassword: "wrong",
		},
	})
	if resBad.Status != model.StatusDown || !strings.Contains(resBad.Message, "WRONGPASS") {
		t.Fatalf("expected Redis WRONGPASS DOWN, got %+v", resBad)
	}
}

func handleMockRedisConn(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	for {
		args, err := readMockRESPArray(r)
		if err != nil || len(args) == 0 {
			return
		}
		cmd := strings.ToUpper(args[0])
		switch cmd {
		case "AUTH":
			if (len(args) == 2 && args[1] == "secret") || (len(args) == 3 && args[1] == "vigir" && args[2] == "secret") {
				_, _ = conn.Write([]byte("+OK\r\n"))
			} else {
				_, _ = conn.Write([]byte("-WRONGPASS invalid username-password pair\r\n"))
			}
		case "PING":
			_, _ = conn.Write([]byte("+PONG\r\n"))
		default:
			_, _ = conn.Write([]byte(fmt.Sprintf("-ERR unknown command %q\r\n", cmd)))
		}
	}
}

func readMockRESPArray(r *bufio.Reader) ([]string, error) {
	hdr, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	hdr = strings.TrimRight(hdr, "\r\n")
	if !strings.HasPrefix(hdr, "*") {
		return nil, fmt.Errorf("expected RESP array, got %q", hdr)
	}
	n, err := strconv.Atoi(hdr[1:])
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		lenLine, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		lenLine = strings.TrimRight(lenLine, "\r\n")
		if !strings.HasPrefix(lenLine, "$") {
			return nil, fmt.Errorf("expected bulk string, got %q", lenLine)
		}
		blen, err := strconv.Atoi(lenLine[1:])
		if err != nil {
			return nil, err
		}
		buf := make([]byte, blen+2)
		if _, err := r.Read(buf); err != nil {
			return nil, err
		}
		out = append(out, string(buf[:blen]))
	}
	return out, nil
}

func TestPostgresCheckerClosedPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	res := Run(context.Background(), model.Monitor{
		ID:             5,
		Type:           model.MonitorTypePostgres,
		Target:         fmt.Sprintf("127.0.0.1:%d/postgres", port),
		TimeoutSeconds: 2,
		Config: model.MonitorConfig{
			PGHost:     "127.0.0.1",
			PGPort:     port,
			PGDatabase: "postgres",
			PGUser:     "postgres",
			PGSSLMode:  "disable",
		},
	})
	if res.Status != model.StatusDown || !strings.Contains(res.Message, "postgres connect") {
		t.Fatalf("expected postgres connect failure, got %+v", res)
	}
}
