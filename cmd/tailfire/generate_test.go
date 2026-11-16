package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/prometheus/prometheus/discovery/targetgroup"
	"github.com/stretchr/testify/require"
)

func runGenerate(t *testing.T, handler http.HandlerFunc, perm os.FileMode) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "tailscale.json")
	g := &GenerateCmd{OutputFile: out, OutputPerm: perm}
	require.NoError(t, g.Run(&Globals{ConfigFile: writeConfig(t, handler, "")}))
	return out
}

func TestGenerate(t *testing.T) {
	out := runGenerate(t, MockTailscaleAPI, 0o600)

	data, err := os.ReadFile(out)
	require.NoError(t, err)
	var tgs []*targetgroup.Group
	require.NoError(t, json.Unmarshal(data, &tgs))
	require.Len(t, tgs, 3)
	require.Equal(t, "100.101.101.102", string(tgs[0].Targets[0]["__address__"]))

	info, err := os.Stat(out)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

func TestGenerateEmpty(t *testing.T) {
	out := runGenerate(t, emptyTailscaleAPI, 0o644)

	data, err := os.ReadFile(out)
	require.NoError(t, err)
	require.JSONEq(t, `[]`, string(data))
}
