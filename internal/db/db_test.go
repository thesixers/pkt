package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDBPathDefault(t *testing.T) {
	t.Setenv("PKT_CONFIG_DIR", "")
	home := t.TempDir()
	t.Setenv("HOME", home)

	got, err := DBPath()
	if err != nil {
		t.Fatalf("DBPath() error = %v", err)
	}
	want := filepath.Join(home, ".pkt", "pkt2.db")
	if got != want {
		t.Errorf("DBPath() = %q, want %q", got, want)
	}
}

func TestDBPathEnvOverride(t *testing.T) {
	customDir := t.TempDir()
	t.Setenv("PKT_CONFIG_DIR", customDir)

	got, err := DBPath()
	if err != nil {
		t.Fatalf("DBPath() error = %v", err)
	}
	want := filepath.Join(customDir, "pkt2.db")
	if got != want {
		t.Errorf("DBPath() = %q, want %q", got, want)
	}
}

func TestDBPathInitDBUsesConfigDir(t *testing.T) {
	for _, tc := range []struct {
		name string
		fn   func() error
	}{
		{"Connect", Connect},
		{"InitDB", InitDB},
	} {
		t.Run(tc.name, func(t *testing.T) {
			customDir := filepath.Join(t.TempDir(), "custom-pkt")
			t.Setenv("PKT_CONFIG_DIR", customDir)
			t.Cleanup(func() {
				if DB != nil {
					_ = DB.Close()
					DB = nil
				}
			})

			if err := tc.fn(); err != nil {
				t.Fatalf("%s() error = %v", tc.name, err)
			}
			dbFile := filepath.Join(customDir, "pkt2.db")
			if _, err := os.Stat(dbFile); err != nil {
				t.Errorf("expected database file at %q, stat error = %v", dbFile, err)
			}
			if !strings.HasSuffix(dbFile, "pkt2.db") {
				t.Errorf("unexpected db filename: %q", dbFile)
			}
		})
	}
}
