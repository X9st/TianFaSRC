package mcpclient

import (
	"context"
	"strings"
	"testing"
)

func TestContainerArgsCarryEgressIsolation(t *testing.T) {
	store := Store{Network: "tianfa-egress", CACert: "/data/ca/ca.crt"}
	args := strings.Join(store.containerArgs("tianfa-mcp-x", "egress", "ghcr.io/acme/mcp:1"), " ")
	for _, want := range []string{
		"--network tianfa-egress",
		"--dns 127.0.0.1",
		"--read-only",
		"--cap-drop ALL",
		"--security-opt no-new-privileges",
		"--tmpfs /run/tianfa:rw,noexec,nosuid,size=64k,mode=1777",
		"--tmpfs /etc/tianfa:rw,noexec,nosuid,size=1m,mode=1777",
		"ghcr.io/acme/mcp:1 sleep infinity",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("args missing %q:\n%s", want, args)
		}
	}
	none := strings.Join(store.containerArgs("tianfa-mcp-y", "none", "ghcr.io/acme/mcp:1"), " ")
	if !strings.Contains(none, "--network none") || strings.Contains(none, "--dns") {
		t.Fatalf("none mode=%s", none)
	}
}

func TestWithProxyToken(t *testing.T) {
	got, err := withProxyToken("http://172.30.0.2:8081", "abc")
	if err != nil || got != "http://tianfa:abc@172.30.0.2:8081" {
		t.Fatalf("got=%q err=%v", got, err)
	}
	if _, err := withProxyToken("not-a-url", "abc"); err == nil {
		t.Fatal("invalid base must fail")
	}
}

func TestEnvFileQuotesValues(t *testing.T) {
	store := Store{}
	file, err := store.envFile(context.Background(), "org", Server{}, "http://tianfa:tok@172.30.0.2:8081")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(file, "export HTTP_PROXY='http://tianfa:tok@172.30.0.2:8081'") {
		t.Fatalf("env=%s", file)
	}
	if !strings.Contains(file, "export NO_PROXY='127.0.0.1,localhost'") {
		t.Fatalf("env=%s", file)
	}
	quoted := shellQuote("a'b")
	if quoted != `'a'\''b'` {
		t.Fatalf("quote=%s", quoted)
	}
}
