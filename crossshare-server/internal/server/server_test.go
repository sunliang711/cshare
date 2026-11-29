package server

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"crossshare-server/internal/config"
)

func TestLogStartupConfig(t *testing.T) {
	cases := []struct {
		name        string
		storageType string
		tlsEnabled  bool
		wantStorage string
	}{
		{name: "memory", storageType: "memory", wantStorage: "memory"},
		{name: "redis", storageType: "redis", tlsEnabled: true, wantStorage: "redis"},
		{name: "empty selects redis", wantStorage: "redis"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{
				Server: config.ServerConfig{
					Port:      10431,
					TLSEnable: tc.tlsEnabled,
					DataDir:   "/data",
					MasterKey: "test-sensitive-master-key",
					KeyPath:   "/test-sensitive/key.pem",
				},
				Storage: config.StorageConfig{Type: tc.storageType},
				Redis: config.RedisConfig{
					Addr:     "127.0.0.1:6379",
					Username: "test-sensitive-username",
					Password: "test-sensitive-password",
					DB:       2,
				},
			}
			var output bytes.Buffer
			logStartupConfig(zerolog.New(&output), cfg, Version("test"), ":10431")

			var got map[string]any
			require.NoError(t, json.Unmarshal(output.Bytes(), &got))
			want := map[string]any{
				"level":        "info",
				"message":      "starting HTTP server",
				"version":      "test",
				"addr":         ":10431",
				"port":         float64(10431),
				"storage_type": tc.wantStorage,
				"tls_enabled":  tc.tlsEnabled,
				"data_dir":     "/data",
			}
			if tc.wantStorage == "redis" {
				want["redis_addr"] = cfg.Redis.Addr
				want["redis_db"] = float64(cfg.Redis.DB)
			}
			require.Equal(t, want, got)
			require.NotContains(t, output.String(), "test-sensitive")
		})
	}
}
