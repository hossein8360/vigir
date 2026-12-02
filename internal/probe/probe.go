package probe

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hossein8360/vigir/internal/checker"
	"github.com/hossein8360/vigir/internal/model"
)

// Config holds runtime configuration for a remote `vigir probe` agent.
type Config struct {
	ServerURL          string
	Token              string
	Region             string
	DockerHost         string
	PollInterval       time.Duration
	Workers            int
	InsecureSkipVerify bool
	Version            string
}

// ParseFlags parses CLI flags and environment variables for `vigir probe`.
func ParseFlags(args []string, version string) (Config, error) {
	cfg := Config{
		DockerHost:   "unix:///var/run/docker.sock",
		PollInterval: 10 * time.Second,
		Workers:      8,
		Version:      version,
	}
	if v := os.Getenv("VIGIR_PROBE_SERVER"); v != "" {
		cfg.ServerURL = v
	}
	if v := os.Getenv("VIGIR_PROBE_TOKEN"); v != "" {
		cfg.Token = v
	}
	if v := os.Getenv("VIGIR_PROBE_REGION"); v != "" {
		cfg.Region = v
	}
	if v := os.Getenv("VIGIR_DOCKER_HOST"); v != "" {
		cfg.DockerHost = v
	}
	if v := os.Getenv("VIGIR_PROBE_WORKERS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.Workers = n
		}
	}

	fs := flag.NewFlagSet("probe", flag.ContinueOnError)
	fs.StringVar(&cfg.ServerURL, "server", cfg.ServerURL, "Central vigir server URL")
	fs.StringVar(&cfg.Token, "token", cfg.Token, "Probe authentication token")
	fs.StringVar(&cfg.Region, "region", cfg.Region, "Region identifier (e.g. eu-central)")
	fs.StringVar(&cfg.DockerHost, "docker-host", cfg.DockerHost, "Docker Engine socket or TCP endpoint")
	fs.DurationVar(&cfg.PollInterval, "poll-interval", cfg.PollInterval, "Task polling interval")
	fs.IntVar(&cfg.Workers, "workers", cfg.Workers, "Maximum concurrent check workers")
	fs.BoolVar(&cfg.InsecureSkipVerify, "insecure-skip-verify", false, "Skip TLS verification when talking to central server")

	if err := fs.Parse(args); err != nil {
		return cfg, err
	}

	cfg.ServerURL = strings.TrimRight(strings.TrimSpace(cfg.ServerURL), "/")
	cfg.Token = strings.TrimSpace(cfg.Token)
	cfg.Region = strings.TrimSpace(cfg.Region)

	if cfg.ServerURL == "" {
		return cfg, fmt.Errorf("--server is required")
	}
	if cfg.Token == "" {
		return cfg, fmt.Errorf("--token is required")
	}
	if cfg.Region == "" {
		return cfg, fmt.Errorf("--region is required")
	}
	if cfg.Workers < 1 {
		cfg.Workers = 1
	}
	if cfg.PollInterval < 2*time.Second {
		cfg.PollInterval = 2 * time.Second
	}
	return cfg, nil
}

// SignReport computes the HMAC-SHA256 signature header over body using sha256(token).
func SignReport(token string, body []byte) string {
	keySum := sha256.Sum256([]byte(token))
	keyHex := hex.EncodeToString(keySum[:])
	mac := hmac.New(sha256.New, []byte(keyHex))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// Agent runs assigned checks locally in a region and reports signed batches back to central vigir.
type Agent struct {
	cfg      Config
	client   *http.Client
	vitals   *VitalsCollector
	mu       sync.Mutex
	monitors map[int64]model.Monitor
	nextRun  map[int64]time.Time
	inFlight map[int64]bool
	jobs     chan model.Monitor
	results  chan model.ProbeResultItem
	wg       sync.WaitGroup
}

// NewAgent initializes a regional probe Agent.
func NewAgent(cfg Config) *Agent {
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: cfg.InsecureSkipVerify, //nolint:gosec // controlled by CLI flag
		},
	}
	return &Agent{
		cfg: cfg,
		client: &http.Client{
			Timeout:   15 * time.Second,
			Transport: tr,
		},
		vitals:   &VitalsCollector{},
		monitors: make(map[int64]model.Monitor),
		nextRun:  make(map[int64]time.Time),
		inFlight: make(map[int64]bool),
		jobs:     make(chan model.Monitor, cfg.Workers*4),
		results:  make(chan model.ProbeResultItem, 256),
	}
}

// Run executes the probe loop until ctx is canceled.
func (a *Agent) Run(ctx context.Context) error {
	log.Printf("vigir probe starting (region=%s server=%s workers=%d)",
		a.cfg.Region, a.cfg.ServerURL, a.cfg.Workers)

	for i := 0; i < a.cfg.Workers; i++ {
		a.wg.Add(1)
		go a.worker(ctx)
	}

	a.wg.Add(1)
	go a.reportLoop(ctx)

	a.wg.Add(1)
	go a.scheduleLoop(ctx)

	if err := a.pollTasks(ctx); err != nil {
		log.Printf("probe initial task poll failed: %v", err)
	}

	pollTicker := time.NewTicker(a.cfg.PollInterval)
	defer pollTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			a.wg.Wait()
			return nil
		case <-pollTicker.C:
			if err := a.pollTasks(ctx); err != nil {
				log.Printf("probe task poll failed: %v", err)
			}
		}
	}
}

func (a *Agent) pollTasks(ctx context.Context) error {
	u := fmt.Sprintf("%s/api/v1/probes/tasks?region=%s&version=%s",
		a.cfg.ServerURL,
		url.QueryEscape(a.cfg.Region),
		url.QueryEscape(a.cfg.Version),
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.cfg.Token)

	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var payload struct {
		Monitors []model.Monitor `json:"monitors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return err
	}

	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()

	seen := make(map[int64]bool, len(payload.Monitors))
	for _, m := range payload.Monitors {
		seen[m.ID] = true
		a.monitors[m.ID] = m
		if _, exists := a.nextRun[m.ID]; !exists {
			jitterMax := min(m.IntervalSeconds, 5)
			var delay time.Duration
			if jitterMax > 0 {
				delay = time.Duration(rand.IntN(jitterMax*1000)) * time.Millisecond
			}
			a.nextRun[m.ID] = now.Add(delay)
		}
	}
	for id := range a.monitors {
		if !seen[id] {
			delete(a.monitors, id)
			delete(a.nextRun, id)
		}
	}
	return nil
}

func (a *Agent) scheduleLoop(ctx context.Context) {
	defer a.wg.Done()
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := time.Now()
			a.mu.Lock()
			for id, m := range a.monitors {
				due := a.nextRun[id]
				if now.Before(due) || a.inFlight[id] {
					continue
				}
				interval := time.Duration(m.IntervalSeconds) * time.Second
				if interval <= 0 {
					interval = 60 * time.Second
				}
				a.inFlight[id] = true
				a.nextRun[id] = now.Add(interval)

				select {
				case a.jobs <- m:
				default:
					delete(a.inFlight, id)
					a.nextRun[id] = now.Add(time.Second)
				}
			}
			a.mu.Unlock()
		}
	}
}

func (a *Agent) worker(ctx context.Context) {
	defer a.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case m := <-a.jobs:
			func() {
				defer func() {
					a.mu.Lock()
					delete(a.inFlight, m.ID)
					a.mu.Unlock()
				}()
				if ctx.Err() != nil {
					return
				}
				res := checker.RunWithOptions(ctx, m, checker.Options{
					DockerHost: a.cfg.DockerHost,
				})
				item := model.ProbeResultItem{
					MonitorID:        m.ID,
					Status:           res.Status,
					LatencyMs:        res.LatencyMs,
					StatusCode:       res.StatusCode,
					Message:          res.Message,
					SSLIssuer:        res.SSLIssuer,
					SSLSubject:       res.SSLSubject,
					SSLExpiresAt:     res.SSLExpiresAt,
					SSLDaysRemaining: res.SSLDaysRemaining,
					CheckedAt:        res.CheckedAt,
				}
				select {
				case a.results <- item:
				default:
				}
			}()
		}
	}
}

func (a *Agent) reportLoop(ctx context.Context) {
	defer a.wg.Done()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	lastReport := time.Time{}
	var batch []model.ProbeResultItem
	flush := func(flushCtx context.Context, force bool) {
		if len(batch) == 0 && (!force || time.Since(lastReport) < 15*time.Second) {
			return
		}
		if err := a.sendBatch(flushCtx, batch); err != nil {
			log.Printf("probe report failed (%d items): %v", len(batch), err)
			return
		}
		lastReport = time.Now()
		batch = batch[:0]
	}

	// Send initial host vitals immediately on startup.
	flush(ctx, true)

	for {
		select {
		case <-ctx.Done():
			for {
				select {
				case item := <-a.results:
					batch = append(batch, item)
				default:
					flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					flush(flushCtx, false)
					cancel()
					return
				}
			}
		case item := <-a.results:
			batch = append(batch, item)
			if len(batch) >= 20 {
				flush(ctx, false)
			}
		case <-ticker.C:
			flush(ctx, true)
		}
	}
}

func (a *Agent) sendBatch(ctx context.Context, items []model.ProbeResultItem) error {
	if items == nil {
		items = []model.ProbeResultItem{}
	}
	v := a.vitals.Sample()
	payload := model.ProbeReportPayload{
		Region:       a.cfg.Region,
		ProbeVersion: a.cfg.Version,
		Timestamp:    time.Now().UTC(),
		Vitals:       &v,
		Results:      items,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.ServerURL+"/api/v1/probes/report", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.cfg.Token)
	req.Header.Set("X-Vigir-Probe-Signature", SignReport(a.cfg.Token, raw))

	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	return nil
}
