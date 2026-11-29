package logger

import (
	"os"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

func TestNewWritesPlainText(t *testing.T) {
	output, err := os.CreateTemp(t.TempDir(), "logger-*.log")
	require.NoError(t, err)
	stdout := os.Stdout
	callerMarshal := zerolog.CallerMarshalFunc
	t.Cleanup(func() {
		os.Stdout = stdout
		zerolog.CallerMarshalFunc = callerMarshal
		require.NoError(t, output.Close())
	})
	os.Stdout = output

	log := New()
	log.Info().Str("storage_type", "memory").Msg("starting HTTP server")
	data, err := os.ReadFile(output.Name())
	require.NoError(t, err)
	require.NotContains(t, string(data), "\x1b")
	require.Contains(t, string(data), "INF")
	require.Contains(t, string(data), "starting HTTP server")
	require.Contains(t, string(data), "storage_type=memory")
	require.Contains(t, string(data), "logger/logger_test.go:")
	require.Equal(t, 1, strings.Count(string(data), "\n"))
}
