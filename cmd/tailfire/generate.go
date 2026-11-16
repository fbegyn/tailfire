package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"

	"github.com/prometheus/prometheus/discovery/targetgroup"
)

type GenerateCmd struct {
	OutputFile string      `name:"output.file" default:"tailscale.json" env:"TAILFIRE_OUTPUT_FILE" help:"file to write the tailscale targets too (default: tailscale.json)"`
	OutputPerm os.FileMode `name:"output.perm" default:"0644" env:"TAILFIRE_OUTPUT_PERM" help:"filepermissions on the outputted file (default: 0644)"`
}

func (g *GenerateCmd) Run(globals *Globals) error {
	cfg, err := loadConfig(globals.ConfigFile)
	if err != nil {
		return err
	}
	d, err := NewDiscovery(cfg, nil)
	if err != nil {
		return fmt.Errorf("failed to create discovery: %w", err)
	}

	targetGroups, err := d.refresh(context.Background())
	if err != nil {
		return fmt.Errorf("failed to refresh tailscale targets: %w", err)
	}

	if targetGroups == nil {
		// file SD requires a JSON array, never null
		targetGroups = []*targetgroup.Group{}
	}
	data, err := json.MarshalIndent(targetGroups, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal targets: %w", err)
	}
	if err := os.WriteFile(g.OutputFile, data, g.OutputPerm); err != nil {
		return fmt.Errorf("failed to write output file: %w", err)
	}
	slog.Info("wrote tailscale targets", "file", g.OutputFile, "targets", len(targetGroups))
	return nil
}
