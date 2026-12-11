package browser

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"
)

// fakeDaemon serves browserd's endpoints on a unix socket and records what it
// received, so the client contract is checked without Chromium.
func fakeDaemon(t *testing.T, handler func(path string, body []byte) any) string {
	t.Helper()
	socket := filepath.Join(t.TempDir(), "control.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Skipf("unix sockets unavailable: %v", err)
	}
	mux := http.NewServeMux()
	for _, path := range []string{"/frame", "/input", "/takeover", "/release"} {
		path := path
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			var raw json.RawMessage
			_ = json.NewDecoder(r.Body).Decode(&raw)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(handler(path, raw))
		})
	}
	server := &http.Server{Handler: mux}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() {
		_ = server.Close()
		_ = listener.Close()
	})
	return socket
}

func TestClientFrameRoundTrip(t *testing.T) {
	socket := fakeDaemon(t, func(path string, body []byte) any {
		if path != "/frame" {
			t.Fatalf("unexpected path %s", path)
		}
		var req FrameRequest
		if err := json.Unmarshal(body, &req); err != nil {
			t.Fatalf("bad frame request: %v", err)
		}
		if req.TaskID != "01a24518-4ff3-7841-9c1b-e5b613b820d7" {
			t.Fatalf("task id not forwarded: %q", req.TaskID)
		}
		return Frame{Image: []byte{0xff, 0xd8}, Width: 1280, Height: 800, URL: "https://target/login", TakenOver: true}
	})
	client := Client{Socket: socket, Timeout: 5 * time.Second}
	frame, err := client.Frame(context.Background(), FrameRequest{TaskID: "01a24518-4ff3-7841-9c1b-e5b613b820d7"})
	if err != nil {
		t.Fatal(err)
	}
	if frame.Width != 1280 || frame.Height != 800 || !frame.TakenOver {
		t.Fatalf("frame=%+v", frame)
	}
	if len(frame.Image) != 2 {
		t.Fatalf("image=%v", frame.Image)
	}
}

func TestClientSurfacesDaemonError(t *testing.T) {
	socket := fakeDaemon(t, func(path string, body []byte) any {
		return Frame{Error: "该任务没有正在运行的浏览器会话"}
	})
	client := Client{Socket: socket, Timeout: 5 * time.Second}
	if _, err := client.Frame(context.Background(), FrameRequest{TaskID: "01a24518-4ff3-7841-9c1b-e5b613b820d7"}); err == nil {
		t.Fatal("daemon error must reach the caller")
	}
}

func TestClientRequiresSocket(t *testing.T) {
	client := Client{}
	if _, err := client.Frame(context.Background(), FrameRequest{TaskID: "x"}); err == nil {
		t.Fatal("empty socket must fail loudly, not silently return an empty frame")
	}
}

func TestClientTakeoverAndRelease(t *testing.T) {
	var seen []string
	socket := fakeDaemon(t, func(path string, body []byte) any {
		seen = append(seen, path)
		if path == "/takeover" {
			var req TakeoverRequest
			if err := json.Unmarshal(body, &req); err != nil {
				t.Fatalf("bad takeover request: %v", err)
			}
			if len(req.ProxyToken) != 43 {
				t.Fatalf("proxy token not forwarded: %q", req.ProxyToken)
			}
			return TakeoverState{OK: true, TakenOver: true, ReleaseAt: "2026-12-10T12:00:00Z"}
		}
		return TakeoverState{OK: true}
	})
	client := Client{Socket: socket, Timeout: 5 * time.Second}
	ctx := context.Background()
	if _, err := client.Takeover(ctx, TakeoverRequest{TaskID: "t", ProxyToken: string(make([]byte, 43)), Seconds: 900}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Release(ctx, FrameRequest{TaskID: "t"}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || seen[0] != "/takeover" || seen[1] != "/release" {
		t.Fatalf("calls=%v", seen)
	}
}

func TestClientInputRejectsDaemonRefusal(t *testing.T) {
	socket := fakeDaemon(t, func(path string, body []byte) any {
		return TakeoverState{OK: false, Error: "该会话未处于接管状态，输入已拒绝"}
	})
	client := Client{Socket: socket, Timeout: 5 * time.Second}
	err := client.Input(context.Background(), InputRequest{TaskID: "t", Events: []InputEvent{{Type: "click", X: 10, Y: 20}}})
	if err == nil {
		t.Fatal("refused input must be an error, not a silent no-op")
	}
}
