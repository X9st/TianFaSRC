package skill

import (
	"strings"
	"testing"
)

func TestEmbeddedBuiltinsIncludeFullSrcHuntAndPassValidation(t *testing.T) {
	pkgs, err := Builtins()
	if err != nil {
		t.Fatalf("Builtins() error: %v", err)
	}
	names := map[string]bool{}
	for _, pkg := range pkgs {
		names[pkg.Manifest.Name] = true
		zipBytes := makeZIP(t, map[string]string{"SKILL.md": pkg.Body})
		if _, _, _, err := ValidateZIP(zipBytes); err != nil {
			t.Fatalf("built-in skill %s failed strict ValidateZIP check: %v", pkg.Manifest.Name, err)
		}
	}
	if !names["src-hunt"] || !names["binary-analysis"] {
		t.Fatalf("expected built-in skills src-hunt and binary-analysis; got %v", names)
	}
	if len(pkgs) != len(names) {
		t.Fatalf("duplicate built-in skill names: %v", names)
	}

	recs := RecommendForContext("验证两个测试账号之间的订单查询接口越权与 403 边界", true)
	if len(recs) != 1 || recs[0] != "src-hunt" {
		t.Fatalf("expected only src-hunt in recommended_skills, got: %v", recs)
	}
	kbQueries := RecommendKBQueries("验证两个测试账号之间的订单查询接口越权与 403 边界", true)
	if len(kbQueries) < 2 {
		t.Fatalf("expected context-tailored KB starter queries, got: %v", kbQueries)
	}
}

func TestFullSrcHuntKnowledgeBaseBM25AndCorpora(t *testing.T) {
	files, sections, corpora, err := KBStats()
	if err != nil {
		t.Fatalf("KBStats error: %v", err)
	}
	if files < 110 {
		t.Fatalf("expected >=110 embedded markdown files in src-hunt, got %d", files)
	}
	if sections < 600 {
		t.Fatalf("expected >=600 indexed markdown sections, got %d", sections)
	}
	if corpora < 380 {
		t.Fatalf("expected >=380 structured JSONL corpus records, got %d", corpora)
	}

	// Verify BM25 section search across diverse playbooks, chains, checklists, and payload docs.
	queries := []struct {
		query      string
		expectPath string
	}{
		{"缓存投毒 CDN cache poisoning", "知识库/cache-poisoning-test.md"},
		{"HTTP 请求走私 CL TE smuggling", "知识库/http-smuggling-test.md"},
		{"白盒 鉴权地图 未授权入口", "知识库/白盒-鉴权地图先行.md"},
		{"原型链污染 prototype pollution", "知识库/prototype-pollution-test.md"},
		{"七问门 覆盖率闸 反证门", "rules/evidence-gates.md"},
		{"客户端审计 Electron CEF", "知识库/客户端审计.md"},
	}
	for _, tc := range queries {
		hits, err := SearchKB(tc.query, 5)
		if err != nil || len(hits) == 0 {
			t.Fatalf("SearchKB(%q) failed: hits=%d err=%v", tc.query, len(hits), err)
		}
		found := false
		for _, h := range hits {
			if h.Path == tc.expectPath {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("SearchKB(%q) top-5 did not contain %s; got %+v", tc.query, tc.expectPath, hits)
		}
	}

	// Verify targeted line-range read across KB, attack chains, payload originals, and wordlists.
	for _, p := range []string{
		"知识库/打穿短表.md",
		"知识库/攻击链/01-通用Web与接管.md",
		"知识库/检查表/tsrc-quickref.md",
		"知识库/payload原文/14-auth-bypass-matrix.md",
		"rules/dig-scope-workflow.md",
		"bin/spring-boot-paths.txt",
	} {
		res, err := ReadKB(p, 1, 40)
		if err != nil || res.TotalLines < 20 || !strings.Contains(res.Content, "1:") {
			t.Fatalf("ReadKB(%s) failed: total=%d err=%v", p, res.TotalLines, err)
		}
	}

	// Verify 397-entry JSONL corpus query (including negative false-positive exclusions).
	negHits, err := QueryCorpus("shiro rememberMe", "negative", 5)
	if err != nil || len(negHits) == 0 {
		t.Fatalf("QueryCorpus(shiro rememberMe, negative) failed: %v %v", negHits, err)
	}
	fpHits, err := QueryCorpus("Spring Boot Feign", "framework_fingerprint", 5)
	if err != nil || len(fpHits) == 0 {
		t.Fatalf("QueryCorpus(framework_fingerprint) failed: %v %v", fpHits, err)
	}
}
