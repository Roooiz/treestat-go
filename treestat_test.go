package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFormatSize(t *testing.T) {
	tests := []struct {
		name string
		size int64
		want string
	}{
		{"zero bytes", 0, "0B"},
		{"bytes", 512, "512B"},
		{"kilobytes", 2048, "2.00K"},
		{"megabytes", 5 * 1024 * 1024, "5.00M"},
		{"gigabytes", 2 * 1024 * 1024 * 1024, "2.00G"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := formatSize(tc.size)
			if got != tc.want {
				t.Fatalf("formatSize(%d) = %q, want %q", tc.size, got, tc.want)
			}
		})
	}
}

func TestIsIgnoredWithGlobPatterns(t *testing.T) {
	tp := NewTreePrinter(Config{
		IgnorePatterns: []string{" *.log ", "temp_*", ".git", "[invalid"},
	}, nil, nil)

	tests := []struct {
		name string
		want bool
	}{
		{"app.log", true},
		{"error.log", true},
		{"temp_123", true},
		{".git", true},
		{"[invalid", true},
		{"main.go", false},
		{"readme.md", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tp.isIgnored(tc.name)
			if got != tc.want {
				t.Fatalf("isIgnored(%q) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func TestPrintCountsFilesDirsAndTotalSize(t *testing.T) {
	root := t.TempDir()

	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Makefile"), []byte("all:"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "debug.log"), []byte("log line"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "helper.go"), []byte("package main\n// hi"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	tp := NewTreePrinter(Config{
		ShowSizes:      true,
		ShowExtStats:   true,
		IgnorePatterns: []string{"*.log"},
	}, &out, &errOut)

	if err := tp.Print(root); err != nil {
		t.Fatalf("Print returned unexpected error: %v", err)
	}
	if errOut.Len() != 0 {
		t.Fatalf("unexpected stderr output: %s", errOut.String())
	}

	if tp.totalDirs != 1 {
		t.Fatalf("totalDirs = %d, want 1", tp.totalDirs)
	}
	if tp.totalFiles != 3 {
		t.Fatalf("totalFiles = %d, want 3", tp.totalFiles)
	}

	wantBytes := int64(len("package main") + len("all:") + len("package main\n// hi"))
	if tp.allFilesSize != wantBytes {
		t.Fatalf("allFilesSize = %d, want %d", tp.allFilesSize, wantBytes)
	}

	gotOut := out.String()
	if !strings.HasPrefix(gotOut, root+"\n") {
		t.Fatalf("expected output to start with root %q, got:\n%s", root, gotOut)
	}
	if strings.Contains(gotOut, "debug.log") {
		t.Fatalf("ignored file debug.log appeared in output:\n%s", gotOut)
	}
	wantSummary := "1 directories, 3 files, " + formatSize(wantBytes)
	if !strings.Contains(gotOut, wantSummary) {
		t.Fatalf("expected summary %q in output:\n%s", wantSummary, gotOut)
	}
}

func TestExpandShortFlags(t *testing.T) {
	boolFlags := map[rune]bool{'h': true, 'e': true}
	valueFlags := map[rune]bool{'L': true, 'i': true}

	got := expandShortFlags([]string{"-he", "-L2", "-eL", "3", "./dir"}, boolFlags, valueFlags)
	want := []string{"-h", "-e", "-L", "2", "-e", "-L", "3", "./dir"}

	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("at index %d: got %q, want %q (full got: %v)", i, got[i], want[i], got)
		}
	}
}

func TestPrintMaxDepth(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "deep.txt"), []byte("deep"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	tp := NewTreePrinter(Config{MaxDepth: 1}, &out, nil)
	if err := tp.Print(root); err != nil {
		t.Fatalf("Print returned unexpected error: %v", err)
	}

	if tp.totalDirs != 1 {
		t.Fatalf("totalDirs with MaxDepth=1 = %d, want 1", tp.totalDirs)
	}
	if tp.totalFiles != 0 {
		t.Fatalf("totalFiles with MaxDepth=1 = %d, want 0", tp.totalFiles)
	}
}
