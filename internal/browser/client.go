package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

// Client talks to browserd over its unix socket. Both the tool dispatcher and
// the operator takeover API need the same transport, and the socket is the only
// way in — the container has no network at all.
type Client struct {
	Socket  string
	Timeout time.Duration
}

// post sends one request and decodes the reply. The response size is capped
// because a frame is the largest payload this channel ever carries.
func (c Client) post(ctx context.Context, path string, payload any, out any, limit int64) error {
	if c.Socket == "" {
		return errors.New("浏览器服务未启用")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", c.Socket)
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: timeout}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://browserd"+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("浏览器服务不可达: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("浏览器服务返回 %d", resp.StatusCode)
	}
	if limit <= 0 {
		limit = 8 << 20
	}
	return json.NewDecoder(io.LimitReader(resp.Body, limit)).Decode(out)
}

// Frame returns the current viewport of the task's browser session.
func (c Client) Frame(ctx context.Context, req FrameRequest) (Frame, error) {
	var out Frame
	err := c.post(ctx, "/frame", req, &out, 6<<20)
	if err != nil {
		return out, err
	}
	if out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}

// Input replays operator actions into the session.
func (c Client) Input(ctx context.Context, req InputRequest) error {
	var out TakeoverState
	if err := c.post(ctx, "/input", req, &out, 1<<20); err != nil {
		return err
	}
	if out.Error != "" {
		return errors.New(out.Error)
	}
	if !out.OK {
		return errors.New("浏览器未接受输入")
	}
	return nil
}

// Takeover locks the session for the operator and installs a proxy token so the
// human's navigation is recorded and scope-checked like any other request.
func (c Client) Takeover(ctx context.Context, req TakeoverRequest) (TakeoverState, error) {
	var out TakeoverState
	err := c.post(ctx, "/takeover", req, &out, 1<<20)
	if err != nil {
		return out, err
	}
	if out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}

// Release hands the session back to the workers.
func (c Client) Release(ctx context.Context, req FrameRequest) (TakeoverState, error) {
	var out TakeoverState
	err := c.post(ctx, "/release", req, &out, 1<<20)
	if err != nil {
		return out, err
	}
	if out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}

// Upload puts a file next to the browser so playwright-cli upload can reach it.
// The bytes travel through the daemon rather than a shared volume: the sandbox
// has no volume in common with the browser container.
type UploadRequest struct {
	Name          string `json:"name"`
	ContentBase64 string `json:"content_base64"`
}

type UploadResult struct {
	Name  string `json:"name,omitempty"`
	Bytes int    `json:"bytes,omitempty"`
	Error string `json:"error,omitempty"`
}

func (c Client) Upload(ctx context.Context, req UploadRequest) (UploadResult, error) {
	var out UploadResult
	err := c.post(ctx, "/files", req, &out, 1<<20)
	if err != nil {
		return out, err
	}
	if out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}
