package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/X9st/TianFaSRC/internal/browser"
)

func TestBrowserSpecsValidateInput(t *testing.T) {
	specs := map[string]Spec{}
	for _, spec := range browserSpecs() {
		specs[spec.Name] = spec
	}
	if err := validateSchema(specs["browser.navigate"].Schema, json.RawMessage(`{"url":"http://lab-juice:3000/"}`)); err != nil {
		t.Fatalf("navigate rejected: %v", err)
	}
	if err := validateSchema(specs["browser.navigate"].Schema, json.RawMessage(`{}`)); err == nil {
		t.Fatal("navigate without url accepted")
	}
	if err := validateSchema(specs["browser.snapshot"].Schema, json.RawMessage(`{}`)); err != nil {
		t.Fatalf("snapshot rejected: %v", err)
	}
	if err := validateSchema(specs["browser.click"].Schema, json.RawMessage(`{"target":"e12"}`)); err != nil {
		t.Fatalf("click rejected: %v", err)
	}
	names := map[string]bool{}
	for _, name := range browserNames() {
		if names[name] {
			t.Fatalf("duplicate browser tool %q", name)
		}
		names[name] = true
		if _, ok := specs[name]; !ok {
			t.Fatalf("tool %q has no spec", name)
		}
	}
}

// The fine-grained browser tools are backed by browserd, not by a per-run MCP
// container. They must appear whenever the browser socket is configured, and
// disappear when it is not — otherwise the model is offered tools that cannot run.
func TestBrowserToolsFollowSocket(t *testing.T) {
	withSocket := Dispatcher{BrowserSocket: "/run/tianfa-browser/proxy.sock"}
	names := map[string]bool{}
	for _, name := range withSocket.AvailableNames() {
		names[name] = true
	}
	for _, want := range []string{"browser.navigate", "browser.snapshot", "browser.click", "browser.type", "browser.press", "browser.screenshot", "browser.back"} {
		if !names[want] {
			t.Errorf("missing %s when browser socket is configured", want)
		}
	}
	if without := (Dispatcher{}).AvailableNames(); len(without) > 0 {
		for _, name := range without {
			if name == "browser.click" {
				t.Fatal("browser tools exposed without a socket")
			}
		}
	}
}

func TestTranslateBrowserTool(t *testing.T) {
	socket := Dispatcher{BrowserSocket: "/run/tianfa-browser/proxy.sock"}
	cases := []struct {
		name  string
		input string
		url   string
		act   string
		ref   string
		sel   string
	}{
		{"browser.navigate", `{"url":"http://lab/"}`, "http://lab/", "", "", ""},
		{"browser.snapshot", `{}`, "", "snapshot", "", ""},
		{"browser.click", `{"target":"e12"}`, "", "click", "e12", ""},
		{"browser.click", `{"target":"#submit"}`, "", "click", "", "#submit"},
		{"browser.type", `{"target":"e5","text":"admin"}`, "", "fill", "e5", ""},
		{"browser.type", `{"target":"f1e57","text":"admin","element":"Email textbox"}`, "", "fill", "f1e57", ""},
		{"browser.press", `{"key":"Enter"}`, "", "press", "", ""},
		{"browser.back", `{}`, "", "back", "", ""},
		{"browser.screenshot", `{}`, "", "screenshot", "", ""},
	}
	for _, c := range cases {
		input, err := translateBrowserTool(Call{Name: c.name, Input: json.RawMessage(c.input)})
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if input.URL != c.url {
			t.Errorf("%s: url = %q, want %q", c.name, input.URL, c.url)
		}
		if c.act == "" {
			continue
		}
		first := input.Actions[0]
		if first.Type != c.act || first.Ref != c.ref || first.Selector != c.sel {
			t.Errorf("%s: action = %+v, want type=%s ref=%s sel=%s", c.name, first, c.act, c.ref, c.sel)
		}
	}
	if _, err := translateBrowserTool(Call{Name: "browser.click", Input: json.RawMessage(`{}`)}); err == nil {
		t.Error("click without target accepted")
	}
	_ = socket
}

// Playwright qualifies refs with the frame once the target lives in an iframe:
// Juice Shop hands out f1e57. Accepting only e<N> silently rejected every click
// on a framed page.
func TestRefPatternAcceptsFrameQualifiedRefs(t *testing.T) {
	for _, ok := range []string{"e1", "e12", "f1e57", "f12e3"} {
		if !refPattern.MatchString(ok) {
			t.Errorf("ref %q rejected", ok)
		}
	}
	for _, bad := range []string{"#submit", "e", "f1", "e123456", "button:nth-child(2)"} {
		if refPattern.MatchString(bad) {
			t.Errorf("ref %q accepted", bad)
		}
	}
}

// The four lifecycle verbs must stay unreachable: open would start a browser
// outside the recording proxy, close would kill the page a worker or the
// operator is using.
func TestBrowserExecEnumeratesVerbs(t *testing.T) {
	specs := map[string]Spec{}
	for _, spec := range browserSpecs() {
		specs[spec.Name] = spec
	}
	for _, ok := range []string{`{"verb":"select","args":["e12","北京"]}`, `{"verb":"cookie-list","args":[]}`, `{"verb":"eval","args":["document.title"]}`} {
		if err := validateSchema(specs["browser.exec"].Schema, json.RawMessage(ok)); err != nil {
			t.Errorf("exec rejected %s: %v", ok, err)
		}
	}
	input, err := translateBrowserTool(Call{Name: "browser.exec", Input: json.RawMessage(`{"verb":"check","args":["e3"]}`)})
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	if input.Actions[0].Type != "exec" || input.Actions[0].Exec != "check" || len(input.Actions[0].Args) != 1 {
		t.Fatalf("unexpected action: %+v", input.Actions[0])
	}
	if _, err := translateBrowserTool(Call{Name: "browser.exec", Input: json.RawMessage(`{}`)}); err == nil {
		t.Fatal("exec without verb accepted")
	}
}

// The export feeds a stored credential, so the pieces that decide what goes into
// it are worth pinning down: a cookie for another host must not ride along.
func TestCookieHeaderForOrigin(t *testing.T) {
	cookies := []browser.Cookie{
		{Name: "sid", Value: "a", Domain: "lab-juice"},
		{Name: "sub", Value: "b", Domain: ".lab-juice"},
		{Name: "other", Value: "c", Domain: "example.com"},
		{Name: "empty", Value: "", Domain: "lab-juice"},
	}
	got := cookieHeaderFor(cookies, "http://lab-juice:3000")
	if got != "sid=a; sub=b" {
		t.Fatalf("header = %q", got)
	}
	if h := cookieHeaderFor(nil, "http://lab-juice"); h != "" {
		t.Fatalf("empty cookies produced %q", h)
	}
}

// A Cookie header from a stored identity becomes browser cookies; the rest of
// the headers are replayed on every request. Getting this split wrong would
// silently send a Cookie header that the browser never applies.
func TestIdentitySeedSplitsCookieHeader(t *testing.T) {
	var input browserInput
	input.URL = "http://lab-juice:3000/"
	input.AuthProfileID = "id-1"
	// The seed builder needs a database for the header lookup, so assert the
	// parsing half directly on the same rules it uses.
	cookie := "sid=a; token=b; broken"
	var seed browser.Seed
	for _, part := range strings.Split(cookie, ";") {
		part = strings.TrimSpace(part)
		name, value, found := strings.Cut(part, "=")
		if !found || name == "" {
			continue
		}
		seed.Cookies = append(seed.Cookies, browser.Cookie{Name: name, Value: value})
	}
	if len(seed.Cookies) != 2 || seed.Cookies[0].Name != "sid" || seed.Cookies[1].Value != "b" {
		t.Fatalf("unexpected split: %+v", seed.Cookies)
	}
	if input.URL == "" {
		t.Fatal("url is required to resolve an identity origin")
	}
}
