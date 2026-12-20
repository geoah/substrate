// Command substrate-voice-pe connects a button-operated Voice Preview
// Edition to a Substrate live agent. The bridge is in alpha.
package main

import (
	"cmp"
	"context"
	"errors"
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
	level := new(slog.LevelVar)
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})))
	if err := runMain(os.Args[1:], level); err != nil && !errors.Is(err, flag.ErrHelp) {
		slog.Error("substrate-voice-pe stopped", "err", err)
		os.Exit(1)
	}
}

func runMain(args []string, level *slog.LevelVar) error {
	fs := flag.NewFlagSet("substrate-voice-pe", flag.ContinueOnError)
	var cfg config
	var version, debug bool
	var server, key string
	fs.StringVar(&server, "substrate-url", os.Getenv("SUBSTRATE_URL"), "Substrate HTTPS base URL")
	fs.StringVar(&cfg.agent, "agent", cmp.Or(os.Getenv("SUBSTRATE_VOICE_AGENT"), defaultAgent), "Live agent identity")
	fs.StringVar(&cfg.host, "voice-pe", os.Getenv("ESPHOME_HOST"), "Voice PE host or host:port (default port 6053)")
	// flag prints defaults on --help and on usage errors. Never use a secret as a default.
	fs.StringVar(&cfg.token, "token", "", "Repository bearer token (prefer SUBSTRATE_TOKEN)")
	fs.StringVar(&key, "esphome-psk", "", "Native API encryption key (prefer ESPHOME_PSK)")
	fs.StringVar(&cfg.deviceID, "device-id", os.Getenv("SUBSTRATE_DEVICE_ID"), "Device identifier (default Voice PE MAC)")
	fs.StringVar(&cfg.voice, "voice", os.Getenv("SUBSTRATE_VOICE"), "Override the agent's voice")
	fs.StringVar(&cfg.timezone, "timezone", os.Getenv("SUBSTRATE_TIMEZONE"), "IANA timezone for daily threads")
	fs.StringVar(&cfg.listen, "http-listen", cmp.Or(os.Getenv("VOICE_PE_HTTP_LISTEN"), ":8095"), "Listen address for the speaker's WAV downloads")
	fs.StringVar(&cfg.advertise, "http-advertise", os.Getenv("VOICE_PE_HTTP_ADVERTISE"), "LAN host[:port] the Voice PE can reach (default automatic)")
	fs.DurationVar(&cfg.retry, "reconnect-delay", 3*time.Second, "Delay after device disconnect")
	fs.DurationVar(&cfg.idle, "idle-timeout", time.Minute, "End the conversation after this much inactivity")
	fs.Float64Var(&cfg.gain, "mic-gain", 64, "Maximum adaptive gain (1 to 128, 1 leaves the microphone unchanged)")
	fs.BoolVar(&version, "version", false, "Print version and exit")
	fs.BoolVar(&debug, "debug", false, "Log microphone peaks and playback states")
	if delay := os.Getenv("VOICE_PE_RECONNECT_DELAY"); delay != "" {
		if err := fs.Set("reconnect-delay", delay); err != nil {
			return err
		}
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if version {
		fmt.Println("substrate-voice-pe", build.Version(), "(alpha)")
		return nil
	}
	if fs.NArg() != 0 {
		return errors.New("expected flags only")
	}
	if debug {
		level.Set(slog.LevelDebug)
	}
	if os.Getenv("ESPHOME_PASSWORD") != "" {
		return errors.New("this bridge requires ESPHome 2026.1 or later, replace the legacy password with native API encryption")
	}
	cfg.token = cmp.Or(cfg.token, os.Getenv("SUBSTRATE_TOKEN"))
	if err := cfg.configure(server, cmp.Or(key, os.Getenv("ESPHOME_PSK"))); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	slog.Info("starting substrate-voice-pe (alpha)", "version", build.Version(), "voice_pe", cfg.host, "agent", cfg.agent)
	return cfg.run(ctx)
}
