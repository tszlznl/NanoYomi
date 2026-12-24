package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResolveUsesIndependentDataDirAndFindsYomiHostLauncher(t *testing.T) {
	root := t.TempDir()
	workDir := filepath.Join(root, "app-go")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}

	binName := "yomi-host"
	if runtime.GOOS == "windows" {
		binName = "yomi-host.bat"
	}
	launcher := filepath.Join(root, "host", "build", "install", "yomi-host", "bin", binName)
	if err := os.MkdirAll(filepath.Dir(launcher), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("NANOMYGO_DATA", "")
	t.Setenv("NANO_DATA", "")
	t.Setenv("NANO_HOST", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "xdg"))
	t.Chdir(workDir)

	p, err := Resolve()
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if filepath.Base(p.DataDir) != "NanoYomi-MyGo" || strings.HasSuffix(p.DataDir, string(filepath.Separator)+"NanoYomi") {
		t.Fatalf("expected independent NanoYomi-MyGo data dir, got %s", p.DataDir)
	}
	wantLauncher, _ := filepath.Abs(launcher)
	if p.HostLauncher != wantLauncher {
		t.Fatalf("expected host launcher %s, got %s", wantLauncher, p.HostLauncher)
	}
}
