package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/alecthomas/kong"
	"github.com/stretchr/testify/require"
)

func TestVersionFlag(t *testing.T) {
	for _, args := range [][]string{
		{"--version"},
		{"serve", "--version"},
		{"generate", "--version"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var grammar struct {
				Globals
				Serve    ServeCmd    `cmd:""`
				Generate GenerateCmd `cmd:""`
			}
			var out bytes.Buffer
			exitCode := -1
			parser, err := kong.New(&grammar,
				kong.Vars{"version": version},
				kong.Writers(&out, &out),
				kong.Exit(func(code int) { exitCode = code }),
			)
			require.NoError(t, err)

			// Exit doesn't stop parsing here, so a missing command error
			// may follow; only the version output matters.
			_, _ = parser.Parse(args)
			require.Equal(t, 0, exitCode)
			require.Equal(t, version+"\n", out.String())
		})
	}
}
