package main

import (
	"os"

	"github.com/alecthomas/kong"
)

var cli struct {
	Globals

	Serve    ServeCmd    `cmd:"" help:"serve a Prometheus HTTP SD endpoint"`
	Generate GenerateCmd `cmd:"" help:"generate a Prometheus file SD file"`
}

type Globals struct {
	ConfigFile string           `name:"config.file" default:"config.yaml" env:"TAILFIRE_CONFIG_FILE" help:"location of the config path"`
	Version    kong.VersionFlag `name:"version" help:"print the version and exit"`
}

// flagExplicit reports whether the flag was passed on the command line or
// through one of its environment variables. kong's Value.Set can't be used
// for this, since applying a default also marks the value as set.
func flagExplicit(kctx *kong.Context, name string) bool {
	for _, p := range kctx.Path {
		if p.Flag != nil && p.Flag.Name == name {
			return true
		}
	}
	for _, f := range kctx.Flags() {
		if f.Name != name {
			continue
		}
		for _, env := range f.Envs {
			if _, ok := os.LookupEnv(env); ok {
				return true
			}
		}
	}
	return false
}
