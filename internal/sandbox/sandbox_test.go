package sandbox

import (
	"context"
	"strings"
	"testing"
)

func TestRunArgsCarryIsolationAndEgress(t *testing.T) {
	m := Manager{
		Image: "tianfa-agent:test", Network: "tianfa-egress", DataDir: t.TempDir(),
		EgressURL: "http://tianfa:token@egress:8081", CACert: "/data/ca/ca.crt",
	}
	args := strings.Join(m.runArgs("run-1", "/tmp/work", "http://tianfa:token@egress:8081", m.network()), " ")
	for _, want := range []string{
		"--network tianfa-egress",
		"--dns 127.0.0.1",
		"--read-only",
		"--cap-drop ALL",
		"--security-opt no-new-privileges",
		"HTTP_PROXY=http://tianfa:token@egress:8081",
		"HTTPS_PROXY=http://tianfa:token@egress:8081",
		"SSL_CERT_FILE=/etc/tianfa/ca.crt",
		"REQUESTS_CA_BUNDLE=/etc/tianfa/ca.crt",
		"/etc/tianfa:rw,noexec,nosuid,size=1m",
		"/work:rw,exec,nosuid,size=1g,mode=1777",
		"tianfa-agent:test sleep infinity",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("args missing %q:\n%s", want, args)
		}
	}
}

func TestSandboxDisabledWithoutImage(t *testing.T) {
	m := Manager{}
	if m.enabled() {
		t.Fatal("empty image must disable the sandbox")
	}
	if _, err := m.Exec(context.Background(), "run", "id", 0); err == nil {
		t.Fatal("exec without image should fail")
	}
}

func TestRunIDsFromLabels(t *testing.T) {
	output := " run-1 \n\nrun-2\nrun-1\n"
	ids := runIDsFromLabels(output)
	if len(ids) != 2 || ids[0] != "run-1" || ids[1] != "run-2" {
		t.Fatalf("ids=%v", ids)
	}
	if got := runIDsFromLabels(""); len(got) != 0 {
		t.Fatalf("empty output must yield no ids: %v", got)
	}
}
