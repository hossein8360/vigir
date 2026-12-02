package checker

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hossein8360/vigir/internal/model"
)

const defaultDockerHost = "unix:///var/run/docker.sock"

type dockerInspectResponse struct {
	Name  string `json:"Name"`
	State struct {
		Status   string `json:"Status"`
		Running  bool   `json:"Running"`
		ExitCode int    `json:"ExitCode"`
		Error    string `json:"Error"`
		Health   *struct {
			Status string `json:"Status"`
			Log    []struct {
				ExitCode int    `json:"ExitCode"`
				Output   string `json:"Output"`
			} `json:"Log"`
		} `json:"Health"`
	} `json:"State"`
}

func checkDocker(ctx context.Context, m model.Monitor, opts Options) model.CheckResult {
	res := model.CheckResult{
		MonitorID: m.ID,
		CheckedAt: time.Now().UTC(),
	}

	container := strings.TrimSpace(m.Target)
	if container == "" {
		res.Status = model.StatusDown
		res.Message = "docker container name or ID is required"
		return res
	}

	host := strings.TrimSpace(m.Config.DockerHost)
	if host == "" {
		host = strings.TrimSpace(opts.DockerHost)
	}
	if host == "" {
		host = defaultDockerHost
	}

	client, baseURL, closeFn, err := buildDockerHTTPClient(host)
	if err != nil {
		res.Status = model.StatusDown
		res.Message = err.Error()
		return res
	}
	defer closeFn()

	endpoint := baseURL + "/containers/" + url.PathEscape(container) + "/json"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		res.Status = model.StatusDown
		res.Message = fmt.Sprintf("docker request error: %v", err)
		return res
	}

	start := time.Now()
	resp, err := client.Do(req)
	res.LatencyMs = roundLatency(time.Since(start))
	if err != nil {
		res.Status = model.StatusDown
		res.Message = fmt.Sprintf("docker engine error: %v", err)
		return res
	}
	defer resp.Body.Close()

	res.StatusCode = resp.StatusCode
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))

	if resp.StatusCode == http.StatusNotFound {
		res.Status = model.StatusDown
		res.Message = fmt.Sprintf("container %q not found", container)
		return res
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		res.Status = model.StatusDown
		res.Message = fmt.Sprintf("docker API HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		return res
	}

	var info dockerInspectResponse
	if err := json.Unmarshal(body, &info); err != nil {
		res.Status = model.StatusDown
		res.Message = fmt.Sprintf("decode docker response: %v", err)
		return res
	}

	var lastHealthLog string
	var lastHealthExit int
	if info.State.Health != nil && len(info.State.Health.Log) > 0 {
		last := info.State.Health.Log[len(info.State.Health.Log)-1]
		lastHealthExit = last.ExitCode
		lastHealthLog = strings.TrimSpace(last.Output)
		if len(lastHealthLog) > 160 {
			lastHealthLog = lastHealthLog[:160] + "…"
		}
	}

	if !info.State.Running {
		res.Status = model.StatusDown
		msg := fmt.Sprintf("container %s (exit_code=%d)", info.State.Status, info.State.ExitCode)
		if info.State.Error != "" {
			msg += ": " + info.State.Error
		} else if lastHealthLog != "" {
			msg += ": " + lastHealthLog
		}
		res.Message = msg
		return res
	}

	healthStatus := ""
	if info.State.Health != nil {
		healthStatus = strings.ToLower(strings.TrimSpace(info.State.Health.Status))
	}

	switch healthStatus {
	case "", "healthy":
		res.Status = model.StatusUp
		if healthStatus == "healthy" {
			res.Message = "running (healthy)"
		} else {
			res.Message = "running"
		}
	case "starting":
		res.Status = model.StatusDegraded
		res.Message = "running (healthcheck starting)"
	default:
		res.Status = model.StatusDown
		msg := fmt.Sprintf("container %s (health_exit=%d)", healthStatus, lastHealthExit)
		if lastHealthLog != "" {
			msg += ": " + lastHealthLog
		}
		res.Message = msg
	}
	return res
}

func buildDockerHTTPClient(dockerHost string) (*http.Client, string, func(), error) {
	if strings.HasPrefix(dockerHost, "unix://") {
		sockPath := strings.TrimPrefix(dockerHost, "unix://")
		if sockPath == "" {
			return nil, "", nil, fmt.Errorf("invalid unix docker host %q", dockerHost)
		}
		tr := &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sockPath)
			},
			DisableKeepAlives: true,
		}
		return &http.Client{Transport: tr}, "http://docker", tr.CloseIdleConnections, nil
	}

	normalized := dockerHost
	if strings.HasPrefix(normalized, "tcp://") {
		normalized = "http://" + strings.TrimPrefix(normalized, "tcp://")
	}
	if !strings.HasPrefix(normalized, "http://") && !strings.HasPrefix(normalized, "https://") {
		return nil, "", nil, fmt.Errorf("unsupported docker_host scheme %q", dockerHost)
	}
	tr := &http.Transport{DisableKeepAlives: true}
	return &http.Client{Transport: tr}, strings.TrimRight(normalized, "/"), tr.CloseIdleConnections, nil
}
