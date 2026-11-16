package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alecthomas/kong"
	"github.com/prometheus/prometheus/discovery/targetgroup"
	"github.com/stretchr/testify/require"
)

// newTestRefresher returns a refresher with populated targets, a 60s
// interval and a 10s minimum.
func newTestRefresher(t *testing.T, handler http.HandlerFunc) *refresher {
	t.Helper()
	r := &refresher{
		d:        newTestDiscovery(t, handler),
		min:      10 * time.Second,
		interval: 60 * time.Second,
		ticker:   time.NewTicker(60 * time.Second),
	}
	t.Cleanup(r.ticker.Stop)
	require.NoError(t, r.refresh(context.Background()))
	return r
}

func getTargets(t *testing.T, h http.Handler, header string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/prometheus/targets", nil)
	if header != "" {
		req.Header.Set(refreshIntervalHeader, header)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHandleTargets(t *testing.T) {
	r := newTestRefresher(t, MockTailscaleAPI)

	rec := getTargets(t, r.handleTargets(true), "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))

	var tgs []*targetgroup.Group
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &tgs))
	require.Len(t, tgs, 3)
	require.Equal(t, "100.101.101.102", string(tgs[0].Targets[0]["__address__"]))
}

func TestHandleTargetsEmpty(t *testing.T) {
	r := newTestRefresher(t, emptyTailscaleAPI)

	rec := getTargets(t, r.handleTargets(true), "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `[]`, rec.Body.String())
}

func TestHandleTargetsRefreshInterval(t *testing.T) {
	for _, tc := range []struct {
		name          string
		header        string
		refreshUpdate bool
		want          time.Duration
	}{
		{name: "no header", refreshUpdate: true, want: 60 * time.Second},
		{name: "lowered", header: "30", refreshUpdate: true, want: 30 * time.Second},
		{name: "fractional", header: "15.5", refreshUpdate: true, want: 15500 * time.Millisecond},
		{name: "floored at minimum", header: "0.5", refreshUpdate: true, want: 10 * time.Second},
		{name: "never raised", header: "120", refreshUpdate: true, want: 60 * time.Second},
		{name: "invalid", header: "abc", refreshUpdate: true, want: 60 * time.Second},
		{name: "negative", header: "-5", refreshUpdate: true, want: 60 * time.Second},
		{name: "zero", header: "0", refreshUpdate: true, want: 60 * time.Second},
		{name: "updates disabled", header: "30", refreshUpdate: false, want: 60 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newTestRefresher(t, MockTailscaleAPI)

			rec := getTargets(t, r.handleTargets(tc.refreshUpdate), tc.header)
			require.Equal(t, http.StatusOK, rec.Code)
			require.Equal(t, tc.want, r.interval)
		})
	}
}

func TestHandleTargetsLowersOnlyOnce(t *testing.T) {
	r := newTestRefresher(t, MockTailscaleAPI)
	h := r.handleTargets(true)

	getTargets(t, h, "20")
	getTargets(t, h, "40")
	require.Equal(t, 20*time.Second, r.interval)
}

// writeConfig writes a config file pointing at a mock API with extra YAML
// appended and returns its path.
func writeConfig(t *testing.T, handler http.HandlerFunc, extra string) string {
	t.Helper()
	mock := newMockAPI(t, handler)
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(testConfigYAML(mock.URL)+extra), 0o600))
	return path
}

// parseServe parses args as a serve command line.
func parseServe(t *testing.T, args ...string) (*ServeCmd, *kong.Context) {
	t.Helper()
	var grammar struct {
		Globals
		Serve ServeCmd `cmd:""`
	}
	parser, err := kong.New(&grammar)
	require.NoError(t, err)
	kctx, err := parser.Parse(append([]string{"serve"}, args...))
	require.NoError(t, err)
	return &grammar.Serve, kctx
}

func TestServeSettingsPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name         string
		yaml         string
		args         []string
		env          map[string]string
		wantPort     int
		wantInterval time.Duration
	}{
		{
			name:         "defaults",
			wantPort:     8080,
			wantInterval: 60 * time.Second,
		},
		{
			name:         "yaml over defaults",
			yaml:         "port: 9000\nrefresh_interval: 30s\n",
			wantPort:     9000,
			wantInterval: 30 * time.Second,
		},
		{
			name:         "flags over yaml",
			yaml:         "port: 9000\nrefresh_interval: 30s\n",
			args:         []string{"--port=9100", "--refresh.interval=45"},
			wantPort:     9100,
			wantInterval: 45 * time.Second,
		},
		{
			name:         "env over yaml",
			yaml:         "port: 9000\nrefresh_interval: 30s\n",
			env:          map[string]string{"TAILFIRE_PORT": "9200", "TAILFIRE_REFRESH_INTERVAL": "20"},
			wantPort:     9200,
			wantInterval: 20 * time.Second,
		},
		{
			name:         "explicit flag equal to default still wins",
			yaml:         "port: 9000\n",
			args:         []string{"--port=8080"},
			wantPort:     8080,
			wantInterval: 60 * time.Second,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			cfg, err := loadConfig(writeConfig(t, MockTailscaleAPI, tc.yaml))
			require.NoError(t, err)
			s, kctx := parseServe(t, tc.args...)

			port, interval, minInterval, err := s.settings(cfg, kctx)
			require.NoError(t, err)
			require.Equal(t, tc.wantPort, port)
			require.Equal(t, tc.wantInterval, interval)
			require.Equal(t, 10*time.Second, minInterval)
		})
	}
}

func TestServeSettingsBelowMinimum(t *testing.T) {
	cfg, err := loadConfig(writeConfig(t, MockTailscaleAPI, "refresh_interval: 5s\n"))
	require.NoError(t, err)

	s, kctx := parseServe(t)
	_, _, _, err = s.settings(cfg, kctx)
	require.ErrorContains(t, err, "below the minimum refresh interval")

	s, kctx = parseServe(t, "--refresh.min=5")
	_, interval, _, err := s.settings(cfg, kctx)
	require.NoError(t, err)
	require.Equal(t, 5*time.Second, interval)
}

func TestLoadConfigAPIToken(t *testing.T) {
	path := writeConfig(t, MockTailscaleAPI, "")

	t.Run("from yaml", func(t *testing.T) {
		cfg, err := loadConfig(path)
		require.NoError(t, err)
		require.Equal(t, tailscaleTestAPIKey, cfg.APIToken)
	})

	t.Run("env over yaml", func(t *testing.T) {
		t.Setenv("TAILFIRE_API_TOKEN", "tskey-from-env")
		cfg, err := loadConfig(path)
		require.NoError(t, err)
		require.Equal(t, "tskey-from-env", cfg.APIToken)
	})

	t.Run("missing", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "config.yaml")
		require.NoError(t, os.WriteFile(p, []byte("api_url: https://api.tailscale.com\n"), 0o600))
		_, err := loadConfig(p)
		require.ErrorContains(t, err, "API token is missing")
	})
}
