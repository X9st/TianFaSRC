package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// uploadLimit caps one file. A Worker's tool call is bounded by the API's own
// request cap, and playwright-cli has to read the whole file into the page, so a
// multi-megabyte upload is a mistake long before it is a memory problem.
const uploadLimit = 2 << 20

// safeFileName keeps a model-supplied name from escaping the file root or
// clobbering something the runtime put there.
var safeFileName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

type uploadRequest struct {
	Name          string `json:"name"`
	ContentBase64 string `json:"content_base64"`
}

type uploadResult struct {
	Name  string `json:"name,omitempty"`
	Bytes int    `json:"bytes,omitempty"`
	Error string `json:"error,omitempty"`
}

// fileHandler stores one uploaded file where playwright-cli upload can find it.
// The browser container is read-only apart from tmpfs and its file root, so this
// is the only writable place a page can receive a file from.
func fileHandler(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, uploadLimit*2)
	var input uploadRequest
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		write(w, uploadResult{Error: "上传请求格式错误"})
		return
	}
	name, err := storeUpload(input)
	if err != nil {
		write(w, uploadResult{Error: err.Error()})
		return
	}
	write(w, uploadResult{Name: name.Name, Bytes: name.Bytes})
}

type storedFile struct {
	Name  string
	Bytes int
}

func storeUpload(input uploadRequest) (storedFile, error) {
	name := strings.TrimSpace(input.Name)
	if !safeFileName.MatchString(name) || name == "." || name == ".." {
		return storedFile{}, errors.New("文件名只允许字母数字和 . _ -，长度 1-64")
	}
	if input.ContentBase64 == "" {
		return storedFile{}, errors.New("content_base64 不能为空")
	}
	raw, err := base64.StdEncoding.DecodeString(input.ContentBase64)
	if err != nil {
		return storedFile{}, errors.New("content_base64 不是合法 base64")
	}
	if len(raw) == 0 {
		return storedFile{}, errors.New("文件为空")
	}
	if len(raw) > uploadLimit {
		return storedFile{}, errors.New("文件超过 2MiB")
	}
	if err := os.MkdirAll(fileRoot, 0o700); err != nil {
		return storedFile{}, err
	}
	// 0600: the file belongs to this task's page, not to every session sharing
	// the container.
	path := filepath.Join(fileRoot, name)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return storedFile{}, err
	}
	return storedFile{Name: name, Bytes: len(raw)}, nil
}
