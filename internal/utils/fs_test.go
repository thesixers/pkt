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

	t.Run("invalid names rejected", func(t *testing.T) {
		root := t.TempDir()
		for _, bad := range []string{"", "  ", ".", "..", "../escape", "a/b", `a\b`} {
			if _, err := CreateProjectDir(root, bad); err == nil {
				t.Errorf("expected error for invalid project name %q, got nil", bad)
			}
		}
	})
}

func TestShortPathBoundary(t *testing.T) {
	home := filepath.Join(t.TempDir(), "alice")
	t.Setenv("HOME", home)

	if got := ShortPath(home); got != "~" {
		t.Errorf("ShortPath(home) = %q, want ~", got)
	}
	inside := filepath.Join(home, "proj")
	if got := ShortPath(inside); got != "~/proj" {
		t.Errorf("ShortPath(inside) = %q, want ~/proj", got)
	}
	sibling := home + "-other/proj"
	if got := ShortPath(sibling); got != sibling {
		t.Errorf("ShortPath(sibling) = %q, want unchanged %q", got, sibling)
	}
}

func TestCopyDirPreservesSymlinks(t *testing.T) {
	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "dst")
	if err := os.WriteFile(filepath.Join(src, "real.txt"), []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.txt", filepath.Join(src, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing.txt", filepath.Join(src, "dangling.txt")); err != nil {
		t.Fatal(err)
	}

	if err := CopyItem(src, dst); err != nil {
		t.Fatalf("CopyItem() error = %v", err)
	}

	target, err := os.Readlink(filepath.Join(dst, "link.txt"))
	if err != nil || target != "real.txt" {
		t.Errorf("expected symlink preserved to 'real.txt', got (%q, %v)", target, err)
	}
	dTarget, err := os.Readlink(filepath.Join(dst, "dangling.txt"))
	if err != nil || dTarget != "missing.txt" {
		t.Errorf("expected dangling symlink preserved to 'missing.txt', got (%q, %v)", dTarget, err)
	}
}
