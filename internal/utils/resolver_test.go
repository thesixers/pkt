package utils

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/genesix/pkt/internal/db"
	_ "modernc.org/sqlite"
)

func TestIsULID(t *testing.T) {
	tests := []struct {
		input    string
		expected bool
	}{
		// Valid ULIDs (26 characters, Crockford base32)
		{"01ARZ3NDEKTSV4RRFFQ69G5FAV", true},
		{"01HQJY9J5C8N7XWQR3MBVPKG1N", true},

		// Invalid - wrong length
		{"", false},
		{"01ARZ3NDEKTSV4RRFFQ69G5FA", false},  // 25 chars
		{"01ARZ3NDEKTSV4RRFFQ69G5FAVV", false}, // 27 chars

		// Invalid - not ULID characters
		{"not-a-ulid-at-all!!!!!!!!", false},
		{"OOOOOOOOOOOOOOOOOOOOOOOOOO", false}, // all O's which when parsed may overflow
	}

	for _, test := range tests {
		result := isULID(test.input)
		if result != test.expected {
			t.Errorf("isULID(%q) = %v, expected %v", test.input, result, test.expected)
		}
	}
}

func TestGenerateID(t *testing.T) {
	// Generate multiple IDs and verify they are valid ULIDs
	ids := make(map[string]bool)

	for i := 0; i < 100; i++ {
		id := GenerateID()

		// Check length
		if len(id) != 26 {
			t.Errorf("Generated ID has wrong length: %d (expected 26)", len(id))
		}

		// Check uniqueness
		if ids[id] {
			t.Errorf("Generated duplicate ID: %s", id)
		}
		ids[id] = true

		// Check it's a valid ULID
		if !isULID(id) {
			t.Errorf("Generated invalid ULID: %s", id)
		}
	}
}

func TestGenerateIDUppercase(t *testing.T) {
	// Verify IDs are uppercase
	id := GenerateID()

	for _, c := range id {
		if c >= 'a' && c <= 'z' {
			t.Errorf("Generated ID contains lowercase character: %s", id)
			break
		}
	}
}

func setupResolverTestDB(t *testing.T) {
	t.Helper()
	prev := db.DB
	dbPath := filepath.Join(t.TempDir(), "test.db")
	testDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() {
		_ = testDB.Close()
		db.DB = prev
	})
	db.DB = testDB
	if err := db.RunMigrations(); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
}

func TestResolvePktPath(t *testing.T) {
	setupResolverTestDB(t)

	base := t.TempDir()
	projDir := filepath.Join(base, "proj")
	siblingDir := filepath.Join(base, "proj-secret")
	outsideDir := t.TempDir()

	for _, d := range []string{
		filepath.Join(projDir, "sub"),
		siblingDir,
		outsideDir,
	} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(projDir, "sub", "file.txt"), []byte("ok"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("secret"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(projDir, "sub"), filepath.Join(projDir, "link_in")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(projDir, "link_out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(siblingDir, filepath.Join(projDir, "link_sibling")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outsideDir, "missing-target"), filepath.Join(projDir, "dangling_out")); err != nil {
		t.Fatal(err)
	}

	if _, err := db.CreateProject("RESOLVER01", "proj", projDir, "go", "go"); err != nil {
		t.Fatalf("create project: %v", err)
	}

	t.Run("plain path resolves via Abs", func(t *testing.T) {
		got, err := ResolvePktPath("relative/file.txt")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want, _ := filepath.Abs("relative/file.txt")
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	allowed := []struct {
		input string
		want  string
	}{
		{"@proj", projDir},
		{"@proj/", projDir},
		{"@proj/sub/file.txt", filepath.Join(projDir, "sub", "file.txt")},
		{"@proj/newdir/newfile.txt", filepath.Join(projDir, "newdir", "newfile.txt")},
		{"@proj/link_in/file.txt", filepath.Join(projDir, "link_in", "file.txt")},
	}
	for _, tc := range allowed {
		t.Run("allows "+tc.input, func(t *testing.T) {
			got, err := ResolvePktPath(tc.input)
			if err != nil {
				t.Fatalf("ResolvePktPath(%q) unexpected error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Errorf("ResolvePktPath(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}

	rejected := []string{
		"@proj/../escape",
		"@proj/link_out",
		"@proj/link_out/nonexistent.txt",
		"@proj/link_sibling/secret.txt",
		"@proj/dangling_out",
		"@proj/dangling_out/child.txt",
	}
	for _, input := range rejected {
		t.Run("rejects "+input, func(t *testing.T) {
			if got, err := ResolvePktPath(input); err == nil {
				t.Errorf("ResolvePktPath(%q) succeeded with %q, want error", input, got)
			}
		})
	}
}
