package main

import (
	"os"
	"path/filepath"
	"testing"
)

// open/attach/close/detach must stay unreachable: they would start or steal a
// browser outside the recording proxy and the takeover lock.
func TestValidateExecDeniesLifecycle(t *testing.T) {
	for _, verb := range []string{"open", "attach", "close", "detach"} {
		if err := validateExec(verb, nil); err == nil {
			t.Errorf("%s accepted", verb)
		}
	}
}

func TestValidateExecAllowsPageVerbs(t *testing.T) {
	for _, verb := range []string{"select", "check", "upload", "eval", "cookie-list", "requests", "pdf", "tab-new", "state-save", "press"} {
		if err := validateExec(verb, nil); err != nil {
			t.Errorf("%s rejected: %v", verb, err)
		}
	}
	if err := validateExec("rm-rf", nil); err == nil {
		t.Error("unknown verb accepted")
	}
}

// A path argument outside the file root is how a model would read or write
// something it has no business touching.
func TestValidateExecConfinesFileArgs(t *testing.T) {
	if err := validateExec("upload", []string{"../../../etc/passwd"}); err == nil {
		t.Error("traversal accepted")
	}
	if err := validateExec("upload", []string{"/etc/passwd"}); err == nil {
		t.Error("absolute path outside root accepted")
	}
	if err := validateExec("upload", []string{"a.pdf", "b.pdf"}); err != nil {
		t.Errorf("plain file names rejected: %v", err)
	}
	if err := validateExec("state-load", []string{"auth.json"}); err != nil {
		t.Errorf("state-load rejected: %v", err)
	}
}

func TestValidateExecBoundsArguments(t *testing.T) {
	long := make([]string, 9)
	for i := range long {
		long[i] = "x"
	}
	if err := validateExec("upload", long); err == nil {
		t.Error("too many args accepted")
	}
	if err := validateExec("eval", []string{string(make([]byte, 2049))}); err == nil {
		t.Error("oversized arg accepted")
	}
}

func TestStoreUploadRejectsUnsafeInput(t *testing.T) {
	fileRoot = t.TempDir()
	cases := []struct{ name, body string }{
		{"../escape.pdf", "aGVsbG8="},
		{"sub/dir.pdf", "aGVsbG8="},
		{"", "aGVsbG8="},
		{"ok.pdf", ""},
		{"ok.pdf", "not base64!!"},
		{"ok.pdf", ""},
	}
	for _, c := range cases {
		if _, err := storeUpload(uploadRequest{Name: c.name, ContentBase64: c.body}); err == nil {
			t.Errorf("accepted name=%q body=%q", c.name, c.body)
		}
	}
}

func TestStoreUploadWritesInsideRoot(t *testing.T) {
	fileRoot = t.TempDir()
	got, err := storeUpload(uploadRequest{Name: "shell.php", ContentBase64: "PD9waHAgZWNobyAxOz8+"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "shell.php" || got.Bytes == 0 {
		t.Fatalf("unexpected result: %+v", got)
	}
	raw, err := os.ReadFile(filepath.Join(fileRoot, "shell.php"))
	if err != nil || len(raw) == 0 {
		t.Fatalf("file not written: %v", err)
	}
}
