package utils

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCreateProjectDir(t *testing.T) {
	t.Run("empty root returns error", func(t *testing.T) {
		if _, err := CreateProjectDir("", "app"); err == nil {
			t.Fatal("expected error for empty root, got nil")
		}
		if _, err := CreateProjectDir("   ", "app"); err == nil {
			t.Fatal("expected error for whitespace root, got nil")
		}
	})

	t.Run("single char dot root works without panic", func(t *testing.T) {
		tmp := t.TempDir()
		t.Chdir(tmp)

		got, err := CreateProjectDir(".", "demo")
		if err != nil {
			t.Fatalf("CreateProjectDir(\".\", \"demo\") error = %v", err)
		}
		want := filepath.Join(tmp, "demo")
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		if _, err := os.Stat(got); err != nil {
			t.Errorf("expected directory %q to exist: %v", got, err)
		}
	})

	t.Run("tilde and tilde-slash expand cleanly", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)

		gotHome, err := CreateProjectDir("~", "top-app")
		if err != nil {
			t.Fatalf("CreateProjectDir(\"~\", \"top-app\") error = %v", err)
		}
		if gotHome != filepath.Join(home, "top-app") {
			t.Errorf("got %q, want %q", gotHome, filepath.Join(home, "top-app"))
		}

		gotSub, err := CreateProjectDir("~/workspace", "sub-app")
		if err != nil {
			t.Fatalf("CreateProjectDir(\"~/workspace\", \"sub-app\") error = %v", err)
		}
		if gotSub != filepath.Join(home, "workspace", "sub-app") {
			t.Errorf("got %q, want %q", gotSub, filepath.Join(home, "workspace", "sub-app"))
		}
	})

	t.Run("existing directory returns error", func(t *testing.T) {
		root := t.TempDir()
		if err := os.Mkdir(filepath.Join(root, "exists"), 0755); err != nil {
			t.Fatal(err)
		}
		if _, err := CreateProjectDir(root, "exists"); err == nil {
			t.Fatal("expected error for existing directory, got nil")
		}
	})

	t.Run("normal absolute root creates directory", func(t *testing.T) {
		root := t.TempDir()
		got, err := CreateProjectDir(root, "hello")
		if err != nil {
			t.Fatalf("CreateProjectDir() error = %v", err)
		}
		want := filepath.Join(root, "hello")
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}
