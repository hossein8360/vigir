package checker

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hossein8360/vigir/internal/model"
)

const maxBodyBytes = 1 << 20 // 1 MiB cap for assertion inspection

// Options supplies runtime defaults for checkers (such as the Docker Engine host).
type Options struct {
	DockerHost string
}

// Run executes a single probe for the given monitor within ctx.
func Run(ctx context.Context, m model.Monitor) model.CheckResult {
	return RunWithOptions(ctx, m, Options{})
}

// RunWithOptions executes a single probe using runtime defaults from opts.
func RunWithOptions(ctx context.Context, m model.Monitor, opts Options) model.CheckResult {
	timeout := time.Duration(m.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	checkCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	switch m.Type {
	case model.MonitorTypeHTTP:
		return checkHTTP(checkCtx, m)
	case model.MonitorTypeTCP:
		return checkTCP(checkCtx, m)
	case model.MonitorTypeDNS:
		return checkDNS(checkCtx, m)
	case model.MonitorTypePing:
		return checkPing(checkCtx, m)
	case model.MonitorTypeDocker:
		return checkDocker(checkCtx, m, opts)
	case model.MonitorTypeRedis:
		return checkRedis(checkCtx, m)
	case model.MonitorTypePostgres:
		return checkPostgres(checkCtx, m)
	default:
		return model.CheckResult{
			MonitorID: m.ID,
			Status:    model.StatusDown,
			Message:   fmt.Sprintf("unsupported check type %q", m.Type),
			CheckedAt: time.Now().UTC(),
		}
	}
}

func checkHTTP(ctx context.Context, m model.Monitor) model.CheckResult {
	res := model.CheckResult{
		MonitorID: m.ID,
		CheckedAt: time.Now().UTC(),
	}

	method := strings.ToUpper(strings.TrimSpace(m.Config.Method))
	if method == "" {
		method = http.MethodGet
	}

	var bodyReader io.Reader
	if m.Config.Body != "" {
		bodyReader = strings.NewReader(m.Config.Body)
	}

	req, err := http.NewRequestWithContext(ctx, method, m.Target, bodyReader)
	if err != nil {
		res.Status = model.StatusDown
		res.Message = fmt.Sprintf("invalid request: %v", err)
		return res
	}
	req.Header.Set("User-Agent", "vigir/1.0")
	for k, v := range m.Config.Headers {
		if k != "" {
			req.Header.Set(k, v)
		}
	}

	verifyTLS := true
	if m.Config.VerifyTLS != nil {
		verifyTLS = *m.Config.VerifyTLS
	}
	followRedirects := true
	if m.Config.FollowRedirects != nil {
		followRedirects = *m.Config.FollowRedirects
	}

	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: !verifyTLS, //nolint:gosec // controlled by monitor VerifyTLS option
		},
		DisableKeepAlives: true,
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
	}
	if !followRedirects {
		client.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}

	start := time.Now()
	resp, err := client.Do(req)
	res.LatencyMs = roundLatency(time.Since(start))
	if err != nil {
		res.Status = model.StatusDown
		res.Message = err.Error()
		return res
	}
	defer resp.Body.Close()

	res.StatusCode = resp.StatusCode

	// Inspect TLS certificate details if HTTPS was used.
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		leaf := resp.TLS.PeerCertificates[0]
		res.SSLIssuer = certName(leaf.Issuer.CommonName, leaf.Issuer.String())
		res.SSLSubject = certName(leaf.Subject.CommonName, leaf.Subject.String())
		exp := leaf.NotAfter.UTC()
		res.SSLExpiresAt = &exp
		days := int(math.Floor(time.Until(exp).Hours() / 24))
		res.SSLDaysRemaining = &days
	}

	if !matchStatusRange(resp.StatusCode, m.Config.ExpectedStatus) {
		res.Status = model.StatusDown
		expected := m.Config.ExpectedStatus
		if expected == "" {
			expected = "200-299"
		}
		res.Message = fmt.Sprintf("unexpected status %d (expected %s)", resp.StatusCode, expected)
		return res
	}

	if m.Config.AssertType != "" && m.Config.AssertTarget != "" {
		rawBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
		if readErr != nil {
			res.Status = model.StatusDown
			res.Message = fmt.Sprintf("read body: %v", readErr)
			return res
		}
		if err := assertBody(rawBody, m.Config.AssertType, m.Config.AssertTarget, m.Config.AssertValue); err != nil {
			res.Status = model.StatusDown
			res.Message = err.Error()
			return res
		}
	} else {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	}

	if res.SSLDaysRemaining != nil {
		if *res.SSLDaysRemaining < 0 {
			res.Status = model.StatusDown
			res.Message = fmt.Sprintf("HTTP %d; TLS certificate expired %d days ago", resp.StatusCode, -*res.SSLDaysRemaining)
			return res
		}
		if *res.SSLDaysRemaining <= 30 {
			res.Status = model.StatusDegraded
			res.Message = fmt.Sprintf("HTTP %d; TLS certificate expires in %d days", resp.StatusCode, *res.SSLDaysRemaining)
			return res
		}
	}

	res.Status = model.StatusUp
	res.Message = fmt.Sprintf("HTTP %d", resp.StatusCode)
	return res
}

func checkTCP(ctx context.Context, m model.Monitor) model.CheckResult {
	res := model.CheckResult{
		MonitorID: m.ID,
		CheckedAt: time.Now().UTC(),
	}

	var dialer net.Dialer
	start := time.Now()
	conn, err := dialer.DialContext(ctx, "tcp", m.Target)
	res.LatencyMs = roundLatency(time.Since(start))
	if err != nil {
		res.Status = model.StatusDown
		res.Message = err.Error()
		return res
	}
	_ = conn.Close()

	res.Status = model.StatusUp
	res.Message = fmt.Sprintf("TCP connected to %s", m.Target)
	return res
}

func checkDNS(ctx context.Context, m model.Monitor) model.CheckResult {
	res := model.CheckResult{
		MonitorID: m.ID,
		CheckedAt: time.Now().UTC(),
	}

	resolver := net.DefaultResolver
	if addr := strings.TrimSpace(m.Config.DNSResolver); addr != "" {
		if !strings.Contains(addr, ":") {
			addr += ":53"
		}
		resolver = &net.Resolver{
			PreferGo: true,
			Dial: func(dialCtx context.Context, network, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(dialCtx, network, addr)
			},
		}
	}

	recType := strings.ToUpper(strings.TrimSpace(m.Config.DNSRecordType))
	if recType == "" {
		recType = "A"
	}

	host := strings.TrimSpace(m.Target)
	start := time.Now()
	var records []string
	var err error

	switch recType {
	case "A":
		ips, lookupErr := resolver.LookupIP(ctx, "ip4", host)
		err = lookupErr
		for _, ip := range ips {
			records = append(records, ip.String())
		}
	case "AAAA":
		ips, lookupErr := resolver.LookupIP(ctx, "ip6", host)
		err = lookupErr
		for _, ip := range ips {
			records = append(records, ip.String())
		}
	case "CNAME":
		cname, lookupErr := resolver.LookupCNAME(ctx, host)
		err = lookupErr
		if cname != "" {
			records = append(records, strings.TrimSuffix(cname, "."))
		}
	case "MX":
		mxs, lookupErr := resolver.LookupMX(ctx, host)
		err = lookupErr
		for _, mx := range mxs {
			records = append(records, strings.TrimSuffix(mx.Host, "."))
		}
	case "TXT":
		txts, lookupErr := resolver.LookupTXT(ctx, host)
		err = lookupErr
		records = append(records, txts...)
	default:
		res.Status = model.StatusDown
		res.Message = fmt.Sprintf("unsupported DNS record type %q", recType)
		return res
	}

	res.LatencyMs = roundLatency(time.Since(start))
	if err != nil {
		res.Status = model.StatusDown
		res.Message = err.Error()
		return res
	}
	if len(records) == 0 {
		res.Status = model.StatusDown
		res.Message = fmt.Sprintf("no %s records returned for %s", recType, host)
		return res
	}

	if expected := strings.TrimSpace(m.Config.DNSExpected); expected != "" {
		matched := false
		expNorm := strings.TrimSuffix(strings.ToLower(expected), ".")
		for _, r := range records {
			rNorm := strings.TrimSuffix(strings.ToLower(r), ".")
			if rNorm == expNorm || strings.Contains(rNorm, expNorm) {
				matched = true
				break
			}
		}
		if !matched {
			res.Status = model.StatusDown
			res.Message = fmt.Sprintf("%s records [%s] did not match %q", recType, strings.Join(records, ", "), expected)
			return res
		}
	}

	res.Status = model.StatusUp
	res.Message = fmt.Sprintf("%s: %s", recType, strings.Join(records, ", "))
	return res
}

func matchStatusRange(code int, spec string) bool {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return code >= 200 && code <= 299
	}
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if loStr, hiStr, ok := strings.Cut(part, "-"); ok {
			lo, err1 := strconv.Atoi(strings.TrimSpace(loStr))
			hi, err2 := strconv.Atoi(strings.TrimSpace(hiStr))
			if err1 == nil && err2 == nil && code >= lo && code <= hi {
				return true
			}
		} else if single, err := strconv.Atoi(part); err == nil && code == single {
			return true
		}
	}
	return false
}

func assertBody(body []byte, assertType, target, expected string) error {
	switch assertType {
	case "substring":
		if !strings.Contains(string(body), target) {
			return fmt.Errorf("response body missing substring %q", target)
		}
		return nil
	case "json":
		var doc any
		if err := json.Unmarshal(body, &doc); err != nil {
			return fmt.Errorf("invalid JSON response: %w", err)
		}
		val, ok := lookupJSONPath(doc, target)
		if !ok {
			return fmt.Errorf("JSON path %q not found", target)
		}
		if expected == "" {
			return nil
		}
		actual := fmt.Sprintf("%v", val)
		if actual != expected {
			return fmt.Errorf("JSON path %q = %q (expected %q)", target, actual, expected)
		}
		return nil
	default:
		return nil
	}
}

func lookupJSONPath(doc any, path string) (any, bool) {
	cur := doc
	for _, seg := range strings.Split(path, ".") {
		if seg == "" {
			continue
		}
		switch node := cur.(type) {
		case map[string]any:
			v, exists := node[seg]
			if !exists {
				return nil, false
			}
			cur = v
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil, false
			}
			cur = node[idx]
		default:
			return nil, false
		}
	}
	return cur, true
}

func certName(cn, full string) string {
	if cn != "" {
		return cn
	}
	return full
}

func roundLatency(d time.Duration) float64 {
	ms := float64(d.Microseconds()) / 1000.0
	return math.Round(ms*100) / 100
}
