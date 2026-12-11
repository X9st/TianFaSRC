package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"regexp"
	"strings"
	"time"
)

// dockerproxyd exposes the Docker API to the app over TCP while refusing
// everything the app does not need. Mounting the raw socket into the app makes
// a compromised worker equal to host root; this process only forwards the
// container lifecycle calls the sandbox and browser managers issue, and it
// validates container-create bodies against a whitelist.
//
// Allowed:
//
//	GET  /_ping, /version
//	GET  /containers/json, /containers/{id}/json, /images/{name}/json
//	POST /containers/create, /containers/{id}/start, /containers/{id}/exec, /exec/{id}/start
//	DELETE /containers/{id}
//	GET  /networks/{id}, POST /networks/create, /networks/{id}/connect|disconnect, DELETE /networks/{id}
type proxy struct {
	socket     string
	images     []string
	netPrefix  string
	reverse    *httputil.ReverseProxy
	pathPrefix *regexp.Regexp
}

var versionPrefix = regexp.MustCompile(`^/v[0-9.]+`)

func main() {
	addr := env("DOCKERPROXY_ADDR", ":2375")
	socket := env("DOCKER_SOCKET", "/var/run/docker.sock")
	images := strings.Split(env("DOCKERPROXY_IMAGES", "tianfa-agent:latest,tianfa-browser-mcp:latest"), ",")
	netPrefix := env("DOCKERPROXY_NETWORK_PREFIX", "tianfa-")

	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", socket)
		},
		MaxIdleConns:    16,
		IdleConnTimeout: 30 * time.Second,
	}
	p := &proxy{
		socket: socket, images: images, netPrefix: netPrefix,
		reverse: &httputil.ReverseProxy{
			Director: func(r *http.Request) {
				r.URL.Scheme = "http"
				r.URL.Host = "docker"
			},
			Transport: transport,
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
				http.Error(w, "docker socket unavailable: "+err.Error(), http.StatusBadGateway)
			},
		},
		pathPrefix: versionPrefix,
	}
	srv := &http.Server{Addr: addr, Handler: p, ReadHeaderTimeout: 10 * time.Second}
	log.Printf("dockerproxyd listening on %s (socket %s, images %v)", addr, socket, images)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func (p *proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := p.pathPrefix.ReplaceAllString(r.URL.Path, "")
	if !p.allowed(r.Method, path) {
		log.Printf("denied %s %s", r.Method, r.URL.Path)
		http.Error(w, "docker API call not allowed: "+r.Method+" "+path, http.StatusForbidden)
		return
	}
	if r.Method == http.MethodPost && path == "/containers/create" {
		if err := p.checkCreate(r); err != nil {
			log.Printf("denied container create: %v", err)
			http.Error(w, "container rejected: "+err.Error(), http.StatusForbidden)
			return
		}
	}
	p.reverse.ServeHTTP(w, r)
}

func (p *proxy) allowed(method, path string) bool {
	switch {
	case method == http.MethodGet && (path == "/_ping" || path == "/version"):
		return true
	case method == http.MethodGet && path == "/containers/json":
		return true
	case method == http.MethodGet && path == "/networks":
		return true
	case method == http.MethodGet && match(path, `^/containers/[^/]+/json$`):
		return true
	case method == http.MethodGet && match(path, `^/images/[^/]+/json$`):
		return true
	case method == http.MethodPost && path == "/containers/create":
		return true
	case method == http.MethodPost && match(path, `^/containers/[^/]+/(start|exec)$`):
		return true
	case method == http.MethodPost && match(path, `^/exec/[^/]+/start$`):
		return true
	case method == http.MethodGet && match(path, `^/exec/[^/]+/json$`):
		// The CLI inspects an exec after start to read its exit code; without
		// this the sandbox CA copy reports "docker API call not allowed".
		return true
	case method == http.MethodDelete && match(path, `^/containers/[^/]+$`):
		return true
	case method == http.MethodGet && match(path, `^/networks/[^/]+$`):
		return true
	case method == http.MethodPost && path == "/networks/create":
		return true
	case method == http.MethodPost && match(path, `^/networks/[^/]+/(connect|disconnect)$`):
		return true
	case method == http.MethodDelete && match(path, `^/networks/[^/]+$`):
		return true
	}
	return false
}

func (p *proxy) checkCreate(r *http.Request) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		return err
	}
	r.Body = io.NopCloser(strings.NewReader(string(body)))
	var spec struct {
		Image      string `json:"Image"`
		HostConfig struct {
			Privileged  bool     `json:"Privileged"`
			Binds       []string `json:"Binds"`
			CapAdd      []string `json:"CapAdd"`
			NetworkMode string   `json:"NetworkMode"`
			PidMode     string   `json:"PidMode"`
			IpcMode     string   `json:"IpcMode"`
			Devices     []any    `json:"Devices"`
			SecurityOpt []string `json:"SecurityOpt"`
		} `json:"HostConfig"`
	}
	if err := json.Unmarshal(body, &spec); err != nil {
		return fmt.Errorf("unparsable create body: %w", err)
	}
	allowedImage := false
	for _, image := range p.images {
		if strings.TrimSpace(image) != "" && spec.Image == strings.TrimSpace(image) {
			allowedImage = true
			break
		}
	}
	if !allowedImage {
		return fmt.Errorf("image %q is not allowed", spec.Image)
	}
	hc := spec.HostConfig
	if hc.Privileged || len(hc.Binds) > 0 || len(hc.Devices) > 0 || hc.PidMode == "host" || hc.IpcMode == "host" {
		return errors.New("privileged/host-namespace/bind-mount containers are not allowed")
	}
	for _, cap := range hc.CapAdd {
		return fmt.Errorf("CapAdd %q is not allowed", cap)
	}
	for _, opt := range hc.SecurityOpt {
		if strings.Contains(opt, "unconfined") {
			return fmt.Errorf("SecurityOpt %q is not allowed", opt)
		}
	}
	if hc.NetworkMode != "" && hc.NetworkMode != "none" && hc.NetworkMode != "bridge" && !strings.HasPrefix(hc.NetworkMode, p.netPrefix) {
		return fmt.Errorf("network %q is not allowed", hc.NetworkMode)
	}
	return nil
}

func match(path, pattern string) bool {
	ok, err := regexp.MatchString(pattern, path)
	return err == nil && ok
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
