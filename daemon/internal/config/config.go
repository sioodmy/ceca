package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// Config holds persisted user preferences stored at $XDG_CONFIG_HOME/ceca/config.json.
type Config struct {
	LibraryDir      string `json:"library_dir"`
	Bitrate         int    `json:"bitrate"`
	AutoFetchLyrics bool   `json:"auto_fetch_lyrics"`
	Theme           string `json:"theme"` // "system" | "dark" | "light"
	Port            int    `json:"port"`  // 0 = auto-select ephemeral port (or default 38421)
}

// DaemonInfo is written to $XDG_RUNTIME_DIR/ceca/daemon.json while cecad runs.
type DaemonInfo struct {
	PID        int    `json:"pid"`
	Port       int    `json:"port"`
	BaseURL    string `json:"base_url"`
	Token      string `json:"token"`
	LibraryDir string `json:"library_dir"`
	SocketPath string `json:"socket_path,omitempty"`
}

const DefaultPort = 38421

func DefaultConfig() Config {
	return Config{
		LibraryDir:      DiscoverDefaultLibraryDir(),
		Bitrate:         128,
		AutoFetchLyrics: true,
		Theme:           "dark",
		Port:            DefaultPort,
	}
}

func DiscoverDefaultLibraryDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	candidates := []string{
		filepath.Join(home, "Music"),
		filepath.Join(home, "Muzyka"),
		filepath.Join(home, "Ceca"),
		filepath.Join(home, "ceca"),
	}
	for _, dir := range candidates {
		if info, err := os.Stat(filepath.Join(dir, "ceca.db")); err == nil && !info.IsDir() {
			return dir
		}
	}
	return filepath.Join(home, "Music")
}

func ConfigDir() string {
	if base := os.Getenv("XDG_CONFIG_HOME"); base != "" {
		return filepath.Join(base, "ceca")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "ceca")
}

func StateDir() string {
	if base := os.Getenv("XDG_STATE_HOME"); base != "" {
		return filepath.Join(base, "ceca")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "ceca")
}

func RuntimeDir() string {
	if base := os.Getenv("XDG_RUNTIME_DIR"); base != "" {
		return filepath.Join(base, "ceca")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("ceca-%d", os.Getuid()))
}

func ConfigPath() string {
	return filepath.Join(ConfigDir(), "config.json")
}

func DaemonInfoPath() string {
	return filepath.Join(RuntimeDir(), "daemon.json")
}

func DaemonLockPath() string {
	return filepath.Join(RuntimeDir(), "cecad.lock")
}

func PlaybackStatePath() string {
	return filepath.Join(StateDir(), "playback.json")
}

func Load() (Config, error) {
	cfg := DefaultConfig()
	data, err := os.ReadFile(ConfigPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return DefaultConfig(), err
	}
	if cfg.Bitrate < 32 || cfg.Bitrate > 512 {
		cfg.Bitrate = 128
	}
	if cfg.Theme != "dark" && cfg.Theme != "light" && cfg.Theme != "system" {
		cfg.Theme = "dark"
	}
	if cfg.LibraryDir == "" {
		cfg.LibraryDir = DiscoverDefaultLibraryDir()
	}
	if cfg.Port < 0 || cfg.Port > 65535 {
		cfg.Port = DefaultPort
	}
	return cfg, nil
}

func Save(cfg Config) error {
	if err := os.MkdirAll(ConfigDir(), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := ConfigPath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, ConfigPath())
}

func WriteDaemonInfo(info DaemonInfo) error {
	if err := os.MkdirAll(RuntimeDir(), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	tmp := DaemonInfoPath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, DaemonInfoPath())
}

func ReadDaemonInfo() (*DaemonInfo, error) {
	data, err := os.ReadFile(DaemonInfoPath())
	if err != nil {
		return nil, err
	}
	var info DaemonInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

func RemoveDaemonInfo() {
	_ = os.Remove(DaemonInfoPath())
}

// AcquireInstanceLock acquires an exclusive non-blocking flock for cecad.
func AcquireInstanceLock() (*os.File, error) {
	if err := os.MkdirAll(RuntimeDir(), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(DaemonLockPath(), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("cecad is already running: %w", err)
	}
	return f, nil
}
