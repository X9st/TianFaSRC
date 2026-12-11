package experience

import "testing"

func TestSafeTextRejectsTargetsAndSecrets(t *testing.T) {
	cases := []string{
		"访问 https://victim.example/admin 获取数据",
		"请求 10.0.0.12:8080 的接口",
		"Authorization: Bearer abcdefgh12345678",
		"password=Passw0rd!",
		"-----BEGIN PRIVATE KEY-----",
		"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	}
	for _, value := range cases {
		if _, err := safeText(value, 600, "步骤"); err == nil {
			t.Fatalf("safeText(%q) should be rejected", value)
		}
	}
	ok := "登录后替换对象 id，对比两次响应差异"
	if got, err := safeText(ok, 600, "步骤"); err != nil || got != ok {
		t.Fatalf("safeText kept = %q, err = %v", got, err)
	}
}

func TestSafeTextEnforcesLength(t *testing.T) {
	if _, err := safeText("", 600, "步骤"); err == nil {
		t.Fatal("empty text must be rejected")
	}
	long := make([]byte, 601)
	for i := range long {
		long[i] = 'a'
	}
	if _, err := safeText(string(long), 600, "步骤"); err == nil {
		t.Fatal("oversized text must be rejected")
	}
}

func TestTermsExtractsChineseAndEnglish(t *testing.T) {
	words := terms("越权读取他人购物车 IDOR basket")
	seen := map[string]bool{}
	for _, word := range words {
		seen[word] = true
	}
	if !seen["idor"] || !seen["basket"] {
		t.Fatalf("expected english terms, got %v", words)
	}
	if len(words) == 0 || len(words) > 64 {
		t.Fatalf("term count out of range: %d", len(words))
	}
}
