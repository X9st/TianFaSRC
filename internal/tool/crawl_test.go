package tool

import (
	"net/url"
	"testing"
)

func TestExtractLinksKeepsSameOriginNavigation(t *testing.T) {
	base, err := url.Parse("http://lab-unknown:3000/")
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`<!doctype html><html><body>
		<a href="/hub/overview">Overview</a>
		<a href="/hub/overview#top">Duplicate</a>
		<a href="https://evil.example/steal">Offsite</a>
		<a href="#section">Fragment only</a>
		<form method="post" action="/signin"><input name="u"></form>
		<script src="/static/vendor-9a1c7f.js"></script>
	</body></html>`)
	links, truncated := extractLinks(base, body, 10)
	if truncated {
		t.Fatal("unexpected truncation")
	}
	want := map[string]string{
		"http://lab-unknown:3000/hub/overview":            "link",
		"http://lab-unknown:3000/signin":                  "form",
		"http://lab-unknown:3000/static/vendor-9a1c7f.js": "script",
	}
	if len(links) != len(want) {
		t.Fatalf("got %d links: %+v", len(links), links)
	}
	for _, link := range links {
		source, ok := want[link.URL]
		if !ok || source != link.Source {
			t.Fatalf("unexpected link %+v", link)
		}
	}
}

func TestExtractLinksRespectsLimit(t *testing.T) {
	base, _ := url.Parse("http://lab-unknown:3000/")
	body := []byte(`<a href="/one">1</a><a href="/two">2</a><a href="/three">3</a>`)
	links, truncated := extractLinks(base, body, 2)
	if len(links) != 2 || !truncated {
		t.Fatalf("links=%d truncated=%v", len(links), truncated)
	}
}

func TestExtractJSPathsFindsRouteLiterals(t *testing.T) {
	body := []byte(`(function(){
		var routes={
			search:"/gateway/parcels/search",
			parcel:"/gateway/parcels/",
			preview:"/gateway/render/preview?src=",
			upload:"/gateway/upload/avatar"
		};
		var asset="/static/app.js";
		var home="/";
		var dup="/gateway/parcels/search";
	})();`)
	paths, truncated := extractJSPaths(body, 100)
	if truncated {
		t.Fatal("unexpected truncation")
	}
	want := []string{"/gateway/parcels", "/gateway/parcels/search", "/gateway/render/preview", "/gateway/upload/avatar"}
	if len(paths) != len(want) {
		t.Fatalf("got %v", paths)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Fatalf("paths=%v want=%v", paths, want)
		}
	}
}

func TestExtractJSPathsRespectsLimitAndSkipsAssets(t *testing.T) {
	body := []byte(`var a="/one";var b="/two";var c="/three";var d="/x.css";var e="//cdn.example/lib.js";`)
	paths, truncated := extractJSPaths(body, 2)
	if !truncated {
		t.Fatal("expected truncation")
	}
	if len(paths) != 2 {
		t.Fatalf("got %v", paths)
	}
	for _, item := range paths {
		if item == "/x.css" {
			t.Fatalf("static asset leaked: %v", paths)
		}
	}
}
