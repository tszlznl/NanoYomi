package config

import (
	"os"
	"path/filepath"
	"runtime"
)

// Paths holds resolved runtime directories and launcher paths compatible with NanoYomi.
type Paths struct {
	DataDir      string
	HostDataDir  string
	DBPath       string
	CacheDir     string
	ExtDir       string
	DownloadsDir string
	HostLauncher string
	Portable     bool
}

// Resolve resolves NanoYomi-MyGo's own data and host paths following NANOMYGO_DATA, portable-mygo.txt,
// and NANO_HOST conventions. This application intentionally uses a separate data directory and never
// reads or writes the original NanoYomi library database (~/…/NanoYomi or its portable data/ directory).
func Resolve() (Paths, error) {
	exePath, err := os.Executable()
	if err != nil {
		exePath = "."
	}
	exeDir := filepath.Dir(exePath)

	var dataDir string
	portable := false

	if envData := os.Getenv("NANOMYGO_DATA"); envData != "" {
		dataDir = envData
	} else if envData := os.Getenv("NANO_DATA"); envData != "" {
		// Backward-compatible override, but never point this at an original NanoYomi data directory.
		dataDir = envData
	} else if _, err := os.Stat(filepath.Join(exeDir, "portable-mygo.txt")); err == nil {
		dataDir = filepath.Join(exeDir, "data-mygo")
		portable = true
	} else {
		base, err := os.UserConfigDir()
		if err != nil {
			home, _ := os.UserHomeDir()
			base = filepath.Join(home, ".config")
		}
		dataDir = filepath.Join(base, "NanoYomi-MyGo")
	}

	p := Paths{
		DataDir:      dataDir,
		HostDataDir:  filepath.Join(dataDir, "host"),
		DBPath:       filepath.Join(dataDir, "library.db"),
		CacheDir:     filepath.Join(dataDir, "cache"),
		ExtDir:       filepath.Join(dataDir, "extensions"),
		DownloadsDir: filepath.Join(dataDir, "downloads"),
		HostLauncher: resolveHostLauncher(exeDir),
		Portable:     portable,
	}

	for _, dir := range []string{p.DataDir, p.HostDataDir, p.CacheDir, p.ExtDir, p.DownloadsDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return p, err
		}
	}
	return p, nil
}

func resolveHostLauncher(exeDir string) string {
	if envHost := os.Getenv("NANO_HOST"); envHost != "" {
		return envHost
	}

	// Gradle installDist names the launcher after rootProject.name ("yomi-host") in host/settings.gradle.kts.
	binName := "yomi-host"
	if runtime.GOOS == "windows" {
		binName = "yomi-host.bat"
	}

	candidates := []string{
		filepath.Join(exeDir, "yomi-host", "bin", binName),
		filepath.Join(exeDir, "host", "bin", binName),
		filepath.Join(exeDir, "..", "host", "build", "install", "yomi-host", "bin", binName),
		filepath.Join(exeDir, "..", "..", "host", "build", "install", "yomi-host", "bin", binName),
		filepath.Join("..", "host", "build", "install", "yomi-host", "bin", binName),
		filepath.Join("host", "build", "install", "yomi-host", "bin", binName),
	}
	for _, c := range candidates {
		if abs, err := filepath.Abs(c); err == nil {
			if info, err := os.Stat(abs); err == nil && !info.IsDir() {
				return abs
			}
		}
	}
	return candidates[1]
}
