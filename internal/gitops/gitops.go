package gitops

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/hossein8360/vigir/internal/model"
	"github.com/hossein8360/vigir/internal/storage"
	"gopkg.in/yaml.v3"
)

// MonitorSpec defines a single monitor entry inside monitors.yaml.
type MonitorSpec struct {
	ID              string              `yaml:"id,omitempty"`
	Name            string              `yaml:"name"`
	Type            model.MonitorType   `yaml:"type"`
	Target          string              `yaml:"target,omitempty"`
	Group           string              `yaml:"group,omitempty"`
	Tags            []string            `yaml:"tags,omitempty"`
	IntervalSeconds int                 `yaml:"interval_seconds,omitempty"`
	TimeoutSeconds  int                 `yaml:"timeout_seconds,omitempty"`
	Retries         int                 `yaml:"retries,omitempty"`
	CooldownSeconds int                 `yaml:"cooldown_seconds,omitempty"`
	GraceSeconds    int                 `yaml:"grace_seconds,omitempty"`
	Paused          bool                `yaml:"paused,omitempty"`
	Public          *bool               `yaml:"public,omitempty"`
	Config          model.MonitorConfig `yaml:"config,omitempty"`
}

// FileSpec is the top-level structure of monitors.yaml.
type FileSpec struct {
	Monitors []MonitorSpec `yaml:"monitors"`
}

// ReconcileStats summarizes changes applied during a YAML reconciliation pass.
type ReconcileStats struct {
	Created int
	Updated int
	Deleted int
}

var nonSlugChars = regexp.MustCompile(`[^a-z0-9]+`)
var envPlaceholderRe = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

func expandEnvIfSet(s string) string {
	return envPlaceholderRe.ReplaceAllStringFunc(s, func(match string) string {
		key := match[2 : len(match)-1]
		if val, ok := os.LookupEnv(key); ok {
			return val
		}
		return match
	})
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = nonSlugChars.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// ParseYAML parses and validates a monitors.yaml document.
func ParseYAML(raw []byte) ([]MonitorSpec, error) {
	var doc FileSpec
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse yaml: %w", err)
	}

	seen := make(map[string]struct{}, len(doc.Monitors))
	for i := range doc.Monitors {
		spec := &doc.Monitors[i]
		spec.Name = strings.TrimSpace(spec.Name)
		spec.Target = strings.TrimSpace(spec.Target)
		spec.Group = strings.TrimSpace(spec.Group)
		if spec.Name == "" {
			return nil, fmt.Errorf("monitors[%d]: name is required", i)
		}
		switch spec.Type {
		case model.MonitorTypeHTTP, model.MonitorTypeTCP, model.MonitorTypeDNS, model.MonitorTypePing,
			model.MonitorTypeDocker, model.MonitorTypeRedis:
			if spec.Target == "" {
				return nil, fmt.Errorf("monitors[%d] (%s): target is required", i, spec.Name)
			}
		case model.MonitorTypePostgres:
			spec.Config.PGHost = expandEnvIfSet(strings.TrimSpace(spec.Config.PGHost))
			spec.Config.PGPassword = expandEnvIfSet(spec.Config.PGPassword)
			if spec.Target == "" && spec.Config.PGHost == "" {
				return nil, fmt.Errorf("monitors[%d] (%s): target or config.pg_host is required", i, spec.Name)
			}
			if spec.Target == "" {
				port := spec.Config.PGPort
				if port <= 0 {
					port = 5432
				}
				db := spec.Config.PGDatabase
				if db == "" {
					db = "postgres"
				}
				spec.Target = fmt.Sprintf("%s:%d/%s", spec.Config.PGHost, port, db)
			}
		case model.MonitorTypeHeartbeat:
		default:
			return nil, fmt.Errorf("monitors[%d] (%s): invalid type %q", i, spec.Name, spec.Type)
		}

		if spec.Type == model.MonitorTypeRedis {
			spec.Config.RedisPassword = expandEnvIfSet(spec.Config.RedisPassword)
		}
		for k, v := range spec.Config.Headers {
			spec.Config.Headers[k] = expandEnvIfSet(v)
		}

		key := strings.TrimSpace(spec.ID)
		if key == "" {
			key = slugify(spec.Name)
		}
		if key == "" {
			key = fmt.Sprintf("monitor-%d", i+1)
		}
		spec.ID = key
		if _, dup := seen[key]; dup {
			return nil, fmt.Errorf("duplicate declarative monitor id/key %q", key)
		}
		seen[key] = struct{}{}

		if spec.IntervalSeconds <= 0 {
			spec.IntervalSeconds = 60
		}
		if spec.TimeoutSeconds <= 0 {
			spec.TimeoutSeconds = 10
		}
		if spec.Retries <= 0 {
			spec.Retries = 2
		}
		if spec.CooldownSeconds < 0 {
			spec.CooldownSeconds = 0
		}
		if spec.GraceSeconds < 0 {
			spec.GraceSeconds = 0
		}
		if spec.Group == "" {
			spec.Group = "General"
		}
		if spec.Tags == nil {
			spec.Tags = []string{}
		}
	}
	return doc.Monitors, nil
}

// Reconcile synchronizes declarative YAML monitors into SQLite without touching UI-created monitors.
func Reconcile(ctx context.Context, store *storage.Store, specs []MonitorSpec) (ReconcileStats, error) {
	var stats ReconcileStats
	existingList, err := store.ListMonitors(ctx)
	if err != nil {
		return stats, err
	}

	existingYAML := make(map[string]model.Monitor)
	for _, m := range existingList {
		if m.Source == model.MonitorSourceYAML && m.YAMLKey != "" {
			existingYAML[m.YAMLKey] = m
		}
	}

	desiredKeys := make(map[string]bool, len(specs))
	for _, spec := range specs {
		desiredKeys[spec.ID] = true
		desired := model.Monitor{
			Name:            spec.Name,
			Type:            spec.Type,
			Target:          spec.Target,
			IntervalSeconds: spec.IntervalSeconds,
			TimeoutSeconds:  spec.TimeoutSeconds,
			Retries:         spec.Retries,
			CooldownSeconds: spec.CooldownSeconds,
			GraceSeconds:    spec.GraceSeconds,
			GroupName:       spec.Group,
			Tags:            spec.Tags,
			Paused:          spec.Paused,
			Config:          spec.Config,
			Source:          model.MonitorSourceYAML,
			YAMLKey:         spec.ID,
		}

		cur, found := existingYAML[spec.ID]
		if !found {
			created, err := store.CreateMonitor(ctx, desired)
			if err != nil {
				return stats, fmt.Errorf("create yaml monitor %q: %w", spec.ID, err)
			}
			if spec.Public == nil || *spec.Public {
				_ = store.AttachMonitorToDefaultStatusPage(ctx, created.ID)
			}
			stats.Created++
			continue
		}

		if !declarativeEqual(cur, desired) {
			desired.ID = cur.ID
			if _, err := store.UpdateMonitor(ctx, desired); err != nil {
				return stats, fmt.Errorf("update yaml monitor %q: %w", spec.ID, err)
			}
			stats.Updated++
		}
	}

	for key, cur := range existingYAML {
		if desiredKeys[key] {
			continue
		}
		if err := store.DeleteMonitor(ctx, cur.ID); err != nil {
			return stats, fmt.Errorf("delete yaml monitor %q: %w", key, err)
		}
		stats.Deleted++
	}

	return stats, nil
}

func declarativeEqual(cur, desired model.Monitor) bool {
	return cur.Name == desired.Name &&
		cur.Type == desired.Type &&
		cur.Target == desired.Target &&
		cur.IntervalSeconds == desired.IntervalSeconds &&
		cur.TimeoutSeconds == desired.TimeoutSeconds &&
		cur.Retries == desired.Retries &&
		cur.CooldownSeconds == desired.CooldownSeconds &&
		cur.GraceSeconds == desired.GraceSeconds &&
		cur.GroupName == desired.GroupName &&
		cur.Paused == desired.Paused &&
		reflect.DeepEqual(cur.Tags, desired.Tags) &&
		reflect.DeepEqual(cur.Config, desired.Config)
}

// ExportYAML serializes monitors into a clean declarative monitors.yaml document,
// redacting secret credential fields with ${ENV_VAR} placeholders.
func ExportYAML(monitors []model.Monitor) ([]byte, error) {
	specs := make([]MonitorSpec, 0, len(monitors))
	for _, m := range monitors {
		key := m.YAMLKey
		if key == "" {
			key = slugify(m.Name)
		}
		cfg := m.Config
		if cfg.RedisPassword != "" {
			cfg.RedisPassword = "${REDIS_PASSWORD}"
		}
		if cfg.PGPassword != "" {
			cfg.PGPassword = "${PG_PASSWORD}"
		}
		if len(cfg.Headers) > 0 {
			redacted := make(map[string]string, len(cfg.Headers))
			for hk, hv := range cfg.Headers {
				lower := strings.ToLower(hk)
				if lower == "authorization" || strings.Contains(lower, "token") || strings.Contains(lower, "secret") || strings.Contains(lower, "key") {
					redacted[hk] = "${HTTP_HEADER_SECRET}"
				} else {
					redacted[hk] = hv
				}
			}
			cfg.Headers = redacted
		}
		specs = append(specs, MonitorSpec{
			ID:              key,
			Name:            m.Name,
			Type:            m.Type,
			Target:          m.Target,
			Group:           m.GroupName,
			Tags:            m.Tags,
			IntervalSeconds: m.IntervalSeconds,
			TimeoutSeconds:  m.TimeoutSeconds,
			Retries:         m.Retries,
			CooldownSeconds: m.CooldownSeconds,
			GraceSeconds:    m.GraceSeconds,
			Paused:          m.Paused,
			Config:          cfg,
		})
	}
	return yaml.Marshal(FileSpec{Monitors: specs})
}

// LoadAndReconcile reads path from disk and reconciles it with store.
func LoadAndReconcile(ctx context.Context, store *storage.Store, path string) (ReconcileStats, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ReconcileStats{}, err
	}
	specs, err := ParseYAML(raw)
	if err != nil {
		return ReconcileStats{}, err
	}
	return Reconcile(ctx, store, specs)
}

// Watch performs an initial load/reconcile and watches path for live hot-reload via fsnotify.
func Watch(ctx context.Context, store *storage.Store, path string, onChanged func()) error {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return err
	}

	if stats, err := LoadAndReconcile(ctx, store, absPath); err != nil {
		return fmt.Errorf("initial config load %s: %w", absPath, err)
	} else {
		log.Printf("gitops: reconciled %s (created=%d updated=%d deleted=%d)",
			absPath, stats.Created, stats.Updated, stats.Deleted)
		if onChanged != nil && (stats.Created+stats.Updated+stats.Deleted > 0) {
			onChanged()
		}
	}

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("start fsnotify watcher: %w", err)
	}

	dir := filepath.Dir(absPath)
	base := filepath.Base(absPath)
	if err := watcher.Add(dir); err != nil {
		_ = watcher.Close()
		return fmt.Errorf("watch directory %s: %w", dir, err)
	}

	go func() {
		defer watcher.Close()
		var timer *time.Timer
		var timerCh <-chan time.Time

		reload := func() {
			stats, err := LoadAndReconcile(ctx, store, absPath)
			if err != nil {
				log.Printf("gitops: reload error (%s): %v", absPath, err)
				return
			}
			if stats.Created+stats.Updated+stats.Deleted > 0 {
				log.Printf("gitops: hot-reloaded %s (created=%d updated=%d deleted=%d)",
					absPath, stats.Created, stats.Updated, stats.Deleted)
				if onChanged != nil {
					onChanged()
				}
			}
		}

		for {
			select {
			case <-ctx.Done():
				if timer != nil {
					timer.Stop()
				}
				return
			case ev, ok := <-watcher.Events:
				if !ok {
					return
				}
				if filepath.Base(ev.Name) != base {
					continue
				}
				if ev.Has(fsnotify.Write) || ev.Has(fsnotify.Create) || ev.Has(fsnotify.Rename) || ev.Has(fsnotify.Chmod) {
					if timer == nil {
						timer = time.NewTimer(250 * time.Millisecond)
						timerCh = timer.C
					} else {
						if !timer.Stop() {
							select {
							case <-timer.C:
							default:
							}
						}
						timer.Reset(250 * time.Millisecond)
					}
				}
			case err, ok := <-watcher.Errors:
				if !ok {
					return
				}
				log.Printf("gitops: watcher error: %v", err)
			case <-timerCh:
				timerCh = nil
				timer = nil
				reload()
			}
		}
	}()

	return nil
}
