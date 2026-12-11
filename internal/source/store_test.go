package source

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/X9st/TianFaSRC/internal/task"
)

func testZIP(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func TestParseArchiveIndexesSupportedSource(t *testing.T) {
	files, total, err := parseArchive(testZIP(t, map[string]string{"src/main.go": "package main\nfunc main() {}\n", "src/app.ts": "export const x = 1", "README.md": "docs", "node_modules/pkg/a.js": "ignored"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || total != int64(len("package main\nfunc main() {}\n")+len("export const x = 1")) {
		t.Fatalf("files=%d total=%d", len(files), total)
	}
	for _, file := range files {
		if file.SHA256 != digest(file.Content) {
			t.Fatalf("bad digest %s", file.Path)
		}
	}
}
func TestParseArchiveRejectsUnsafeEntries(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"traversal":    {"../secret.go": "package secret"},
		"absolute":     {"/secret.go": "package secret"},
		"backslash":    {"src\\secret.go": "package secret"},
		"invalid_utf8": {"main.go": "\xff"},
		"nul":          {"main.go": "a\x00b"},
		"oversize":     {"main.go": string(bytes.Repeat([]byte("x"), maxFile+1))},
		"no_source":    {"README.md": "text"},
		"empty_source": {"empty.go": ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := parseArchive(testZIP(t, files))
			if !errors.Is(err, task.ErrInvalid) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestParseArchiveRejectsSymlink(t *testing.T) {
	var data bytes.Buffer
	writer := zip.NewWriter(&data)
	header := &zip.FileHeader{Name: "src/link.go", Method: zip.Deflate}
	header.SetMode(os.ModeSymlink | 0o777)
	entry, err := writer.CreateHeader(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = entry.Write([]byte("../secret")); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err = parseArchive(data.Bytes()); !errors.Is(err, task.ErrInvalid) {
		t.Fatalf("symlink accepted: %v", err)
	}
}
