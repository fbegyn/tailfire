package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/prometheus/common/model"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v2"
	"tailscale.com/client/tailscale"
)

var tailscaleTestAPIKey = "tskey-foo-bar"

// testConfigYAML returns a config file pointing at the mock API on url.
func testConfigYAML(url string) string {
	return fmt.Sprintf(`
---
api_url: %s
api_token: %s
`, url, tailscaleTestAPIKey)
}

// newMockAPI starts a mock Tailscale API server, closed when the test ends.
func newMockAPI(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	tailscale.I_Acknowledge_This_API_Is_Unstable = true
	mock := httptest.NewServer(handler)
	t.Cleanup(mock.Close)
	return mock
}

// newTestDiscovery returns a Discovery backed by a mock API serving handler.
func newTestDiscovery(t *testing.T, handler http.HandlerFunc) *Discovery {
	t.Helper()
	mock := newMockAPI(t, handler)

	var cfg SDConfig
	require.NoError(t, yaml.UnmarshalStrict([]byte(testConfigYAML(mock.URL)), &cfg))

	d, err := NewDiscovery(&cfg, nil)
	require.NoError(t, err)
	return d
}

func TestTailscaleRefresh(t *testing.T) {
	d := newTestDiscovery(t, MockTailscaleAPI)

	tgs, err := d.refresh(context.Background())
	require.NoError(t, err)

	require.Len(t, tgs, 3)

	for i, lbls := range []model.LabelSet{
		{
			"__address__":                                         "100.101.101.102",
			"__meta_tailscale_device_addresses":                   ",100.101.101.102,1234:5678:90ab:cdef:1234:5678:90ab:cdef,",
			"__meta_tailscale_device_id":                          "0000000000000002",
			"__meta_tailscale_device_name":                        "test.foo.bar",
			"__meta_tailscale_device_hostname":                    "test",
			"__meta_tailscale_device_client_version":              "1.56.1",
			"__meta_tailscale_device_os":                          "linux",
			"__meta_tailscale_device_tags":                        ",tag:exit,tag:hass,tag:node,tag:prod,",
			"__meta_tailscale_device_user":                        "foo.bar@prometheus.io",
			"__meta_tailscale_device_is_external":                 "false",
			"__meta_tailscale_device_authorized":                  "true",
			"__meta_tailscale_device_update_available":            "true",
			"__meta_tailscale_device_key_expiry_disabled":         "false",
			"__meta_tailscale_device_blocks_incoming_connections": "false",
		},
		{
			"__address__":                                         "100.101.101.103",
			"__meta_tailscale_device_addresses":                   ",100.101.101.103,1234:5678:90ab:c3ef:1234:5678:90ab:cdef,",
			"__meta_tailscale_device_id":                          "0000000000000003",
			"__meta_tailscale_device_name":                        "test.foo.bar",
			"__meta_tailscale_device_hostname":                    "test",
			"__meta_tailscale_device_client_version":              "1.56.1",
			"__meta_tailscale_device_os":                          "macos",
			"__meta_tailscale_device_tags":                        ",tag:hello,tag:world,tag:bar,",
			"__meta_tailscale_device_user":                        "foo.bar@prometheus.io",
			"__meta_tailscale_device_is_external":                 "false",
			"__meta_tailscale_device_authorized":                  "true",
			"__meta_tailscale_device_update_available":            "true",
			"__meta_tailscale_device_key_expiry_disabled":         "false",
			"__meta_tailscale_device_blocks_incoming_connections": "false",
		},
		{
			"__address__":                                         "100.101.101.104",
			"__meta_tailscale_device_addresses":                   ",100.101.101.104,1234:5678:90ab:c4ef:1234:5678:90ab:cdef,",
			"__meta_tailscale_device_id":                          "0000000000000004",
			"__meta_tailscale_device_name":                        "prometheus.foo.bar",
			"__meta_tailscale_device_hostname":                    "prometheus",
			"__meta_tailscale_device_client_version":              "1.56.1",
			"__meta_tailscale_device_os":                          "android",
			"__meta_tailscale_device_tags":                        ",tag:hello,tag:world,tag:bar,tag:foo,tag:test,",
			"__meta_tailscale_device_user":                        "foo.bar@prometheus.io",
			"__meta_tailscale_device_is_external":                 "false",
			"__meta_tailscale_device_authorized":                  "true",
			"__meta_tailscale_device_update_available":            "false",
			"__meta_tailscale_device_key_expiry_disabled":         "true",
			"__meta_tailscale_device_blocks_incoming_connections": "true",
			"__meta_tailscale_device_enabled_routes":              ",10.0.0.0/8,",
			"__meta_tailscale_device_advertised_routes":           ",192.168.0.0/14,10.0.0.0/8,172.12.0.0/12,",
		},
	} {
		t.Run(fmt.Sprintf("item %d", i), func(t *testing.T) {
			// check sizing on each targetGroup
			tg := tgs[i]
			require.NotNil(t, tg)
			require.NotNil(t, tg.Targets)
			require.Len(t, tg.Targets, 1)

			// validate the targetGroup value
			require.Equal(t, lbls, tgs[i].Targets[0])
			require.Equal(t, lbls, tgs[i].Labels)
		})
	}
}

func TestTailscaleRefreshSkipsDevicesWithoutAddresses(t *testing.T) {
	d := newTestDiscovery(t, mockDevicesAPI(`{"devices":[
		{"id":"a","name":"noaddr.foo.bar","addresses":[]},
		{"id":"b","name":"addr.foo.bar","addresses":["100.64.0.1"]}
	]}`))

	tgs, err := d.refresh(context.Background())
	require.NoError(t, err)
	require.Len(t, tgs, 1)
	require.Equal(t, model.LabelValue("100.64.0.1"), tgs[0].Labels[model.AddressLabel])
}

// emptyTailscaleAPI serves a tailnet without any devices.
var emptyTailscaleAPI = mockDevicesAPI(`{"devices":[]}`)

// mockDevicesAPI returns a mock API handler serving body as the device list.
func mockDevicesAPI(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !mockAuthorized(r) {
			http.Error(w, "bad application key", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v2/tailnet/-/devices" {
			_, _ = w.Write([]byte(body))
		}
	}
}

func mockAuthorized(r *http.Request) bool {
	authHeader := fmt.Sprintf("Basic %s", base64.StdEncoding.EncodeToString([]byte(tailscaleTestAPIKey+":")))
	return r.Header.Get("Authorization") == authHeader
}

func MockTailscaleAPI(w http.ResponseWriter, r *http.Request) {
	if !mockAuthorized(r) {
		http.Error(w, "bad application key", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/api/v2/tailnet/-/devices" {
		tailnetList, err := os.ReadFile("../../testdata/tailnet.json")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_, err = w.Write(tailnetList)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
}
