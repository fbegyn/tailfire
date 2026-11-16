package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/alecthomas/kong"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/prometheus/prometheus/discovery/targetgroup"
)

const refreshIntervalHeader = "X-Prometheus-Refresh-Interval-Seconds"

type ServeCmd struct {
	Port            int    `name:"port" default:"8080" env:"TAILFIRE_PORT" help:"http port for tailfire sd endpoint (default: 8080)"`
	Host            string `name:"host" default:"localhost" env:"TAILFIRE_HOST" help:"http host for tailfire sd endpoint (default: localhost)"`
	RefreshUpdate   bool   `name:"refresh-update" default:"true" negatable:"" env:"TAILFIRE_REFRESH_UPDATE" help:"update the refresh interval based on the X-Prometheus-Refresh-Interval header (default: true)"`
	RefreshInterval int    `name:"refresh.interval" default:"60" env:"TAILFIRE_REFRESH_INTERVAL" help:"initials refresh duration in seconds (default: 60)"`
	RefreshMin      int    `name:"refresh.min" default:"10" env:"TAILFIRE_REFRESH_MIN" help:"lowest refresh duration in seconds the refresh header can set (default: 10)"`
}

// refresher keeps the cached target groups up to date on a ticker whose
// interval can only be lowered at runtime.
type refresher struct {
	d        *Discovery
	min      time.Duration
	mu       sync.RWMutex
	interval time.Duration
	ticker   *time.Ticker
}

func (s *ServeCmd) Run(globals *Globals, kctx *kong.Context) error {
	cfg, err := loadConfig(globals.ConfigFile)
	if err != nil {
		return err
	}
	d, err := NewDiscovery(cfg, nil)
	if err != nil {
		return fmt.Errorf("failed to create discovery: %w", err)
	}

	port, interval, minInterval, err := s.settings(cfg, kctx)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	r := &refresher{d: d, min: minInterval, interval: interval}
	if err := r.refresh(ctx); err != nil {
		return fmt.Errorf("initial refresh failed: %w", err)
	}
	r.ticker = time.NewTicker(interval)
	defer r.ticker.Stop()
	go r.run(ctx)

	prometheus.MustRegister(failuresCount)

	mux := http.NewServeMux()
	mux.Handle("GET /prometheus/targets", r.handleTargets(s.RefreshUpdate))
	mux.Handle("GET /metrics", promhttp.Handler())

	srv := &http.Server{
		Addr:    net.JoinHostPort(s.Host, strconv.Itoa(port)),
		Handler: mux,
	}
	errCh := make(chan error, 1)
	go func() {
		slog.Info("starting up webserver", "addr", srv.Addr, "refresh_interval", interval)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("web server encountered an error: %w", err)
	case <-ctx.Done():
	}

	slog.Info("shutting down webserver")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("failed to shut down web server: %w", err)
	}
	if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	slog.Info("web server shut down cleanly")
	return nil
}

// settings resolves the port and refresh intervals. Flags passed explicitly
// win over the config file, which wins over the flag defaults.
func (s *ServeCmd) settings(cfg *SDConfig, kctx *kong.Context) (port int, interval, minInterval time.Duration, err error) {
	port = s.Port
	if !flagExplicit(kctx, "port") && cfg.Port != 0 {
		port = cfg.Port
	}
	interval = time.Duration(s.RefreshInterval) * time.Second
	if !flagExplicit(kctx, "refresh.interval") && cfg.RefreshInterval != 0 {
		interval = time.Duration(cfg.RefreshInterval)
	}
	minInterval = time.Duration(s.RefreshMin) * time.Second
	if interval < minInterval {
		return 0, 0, 0, fmt.Errorf("refresh interval %s is below the minimum refresh interval %s", interval, minInterval)
	}
	return port, interval, minInterval, nil
}

func (r *refresher) refresh(ctx context.Context) error {
	targetGroups, err := r.d.refresh(ctx)
	if err != nil {
		return err
	}
	if targetGroups == nil {
		// Prometheus HTTP SD requires a JSON array, never null
		targetGroups = []*targetgroup.Group{}
	}
	r.mu.Lock()
	serviceTargetGroup = targetGroups
	r.mu.Unlock()
	return nil
}

func (r *refresher) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.ticker.C:
			if err := r.refresh(ctx); err != nil {
				slog.Error("an error occured during discovery refresh, serving the last known targets", "error", err)
			}
		}
	}
}

// lowerInterval lowers the refresh interval to requested, bounded by the
// minimum interval. The interval is never increased.
func (r *refresher) lowerInterval(requested time.Duration) {
	requested = max(requested, r.min)
	r.mu.Lock()
	defer r.mu.Unlock()
	if requested >= r.interval {
		return
	}
	slog.Info("lowering refresh interval", "from", r.interval, "to", requested)
	r.interval = requested
	r.ticker.Reset(requested)
}

func (r *refresher) handleTargets(refreshUpdate bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if refreshUpdate {
			if v := req.Header.Get(refreshIntervalHeader); v != "" {
				seconds, err := strconv.ParseFloat(v, 64)
				if err != nil || seconds <= 0 {
					slog.Warn("ignoring invalid refresh interval header", "value", v)
				} else {
					r.lowerInterval(time.Duration(seconds * float64(time.Second)))
				}
			}
		}

		r.mu.RLock()
		data, err := json.Marshal(serviceTargetGroup)
		r.mu.RUnlock()
		if err != nil {
			slog.Error("failed to marshal targets", "error", err)
			http.Error(w, "failed to marshal targets", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	})
}
