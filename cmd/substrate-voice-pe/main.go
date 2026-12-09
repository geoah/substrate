// Command substrate-voice-pe bridges a Home Assistant Voice Preview Edition
// device directly to Substrate's live voice and control WebSocket endpoints over
// ESPHome's Native API (:6053), requiring no Home Assistant server.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/geoah/substrate/internal/build"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := runMain(os.Args[1:]); err != nil {
		slog.Error("substrate-voice-pe stopped", "err", err)
		os.Exit(1)
	}
}

func runMain(args []string) error {
	fs := flag.NewFlagSet("substrate-voice-pe", flag.ContinueOnError)

	var cfg Config
	var showVersion bool

	fs.StringVar(&cfg.SubstrateURL, "substrate-url", os.Getenv("SUBSTRATE_URL"), "Substrate base URL (e.g. https://home.example.com)")
	fs.StringVar(&cfg.Token, "token", os.Getenv("SUBSTRATE_TOKEN"), "Substrate API bearer token")
	fs.StringVar(&cfg.Agent, "agent", envOr("SUBSTRATE_VOICE_AGENT", defaultAgent), "Target voice agent identity")
	fs.StringVar(&cfg.VoicePEAddr, "voice-pe", os.Getenv("ESPHOME_HOST"), "ESPHome Voice PE host or host:port (defaults to :6053)")
	fs.StringVar(&cfg.ESPHomePassword, "esphome-password", os.Getenv("ESPHOME_PASSWORD"), "Optional ESPHome Native API password")
	fs.StringVar(&cfg.ESPHomePSK, "esphome-psk", os.Getenv("ESPHOME_PSK"), "Optional ESPHome Noise_NNpsk0 base64 key")
	fs.StringVar(&cfg.DeviceID, "device-id", os.Getenv("SUBSTRATE_DEVICE_ID"), "Logical device identifier (defaults to Voice PE MAC)")
	fs.StringVar(&cfg.Voice, "voice", os.Getenv("SUBSTRATE_VOICE"), "Optional voice name override")
	fs.StringVar(&cfg.Timezone, "timezone", os.Getenv("SUBSTRATE_TIMEZONE"), "Optional IANA timezone for daily voice threads")
	fs.StringVar(&cfg.HTTPListen, "http-listen", envOr("VOICE_PE_HTTP_LISTEN", defaultHTTPListen), "Listen address for streaming WAV playback URLs")
	fs.StringVar(&cfg.HTTPAdvertise, "http-advertise", os.Getenv("VOICE_PE_HTTP_ADVERTISE"), "Optional host[:port] or URL advertised to Voice PE")
	fs.DurationVar(&cfg.ReconnectDelay, "reconnect-delay", envDuration("VOICE_PE_RECONNECT_DELAY", defaultReconnectDelay), "Delay before reconnecting on drop")
	fs.BoolVar(&showVersion, "version", false, "Print version and exit")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if showVersion {
		fmt.Println("substrate-voice-pe", build.Version())
		return nil
	}

	bridge, err := NewBridge(cfg, slog.Default())
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	slog.Info("starting substrate-voice-pe",
		"version", build.Version(),
		"voice_pe", cfg.VoicePEAddr,
		"agent", cfg.Agent)

	if err := bridge.Run(ctx); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return fallback
}
