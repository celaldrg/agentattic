package redact

import (
	"strings"
	"testing"
)

// Secrets are assembled at runtime so this file never contains a
// string that looks like a real credential.
func rep(s string, n int) string { return strings.Repeat(s, n) }

func TestMask(t *testing.T) {
	cases := []struct{ name, in, kind string }{
		{"anthropic", "key sk-ant-" + rep("a1", 20), "anthropic-key"},
		{"openai", "OPENAI sk-proj-" + rep("Zx9", 10), "openai-key"},
		{"github", "token gh" + "p_" + rep("A", 36), "github-token"},
		{"github-pat", "github" + "_pat_" + rep("b", 50), "github-token"},
		{"aws", "AK" + "IA" + rep("Q", 16) + " in env", "aws-access-key"},
		{"google", "AI" + "za" + rep("k", 35), "google-api-key"},
		{"slack", "xo" + "xb-" + rep("1", 12), "slack-token"},
		{"stripe", "sk" + "_live_" + rep("r", 24), "stripe-key"},
		{"jwt", "ey" + "J" + rep("h", 10) + ".ey" + "J" + rep("p", 10) + "." + rep("s", 10), "jwt"},
		{"bearer", "Authorization: Bearer " + rep("t0k", 8), "bearer"},
		{"url", "postgres://app:" + "hunter2pass" + "@db.internal:5432/x", "url-credentials"},
		{"assign", "DB_PASSWORD=" + "s3cretValue!", "assignment"},
		{"json-assign", `{"api_key": "` + rep("v", 12) + `"}`, "assignment"},
		{"email", "mail dev@example.com now", "email"},
		{"pem", "-----BEGIN RSA PRIVATE KEY-----\n" + rep("M", 40) + "\n-----END RSA PRIVATE KEY-----", "private-key"},
	}
	for _, c := range cases {
		out, n := Mask(c.in)
		if n == 0 || !strings.Contains(out, "[REDACTED:"+c.kind+"]") {
			t.Errorf("%s: got %q (n=%d)", c.name, out, n)
		}
	}
}

func TestMaskKeepsContext(t *testing.T) {
	out := String("Authorization: Bearer " + rep("x", 30) + " sent")
	if !strings.HasPrefix(out, "Authorization: Bearer [REDACTED") || !strings.HasSuffix(out, " sent") {
		t.Errorf("context lost: %q", out)
	}
	out = String("postgres://app:" + "pw123456" + "@db/x")
	if out != "postgres://app:[REDACTED:url-credentials]@db/x" {
		t.Errorf("url: %q", out)
	}
}

func TestNoFalsePositives(t *testing.T) {
	for _, s := range []string{
		"go test ./... -run TestCheckout",
		"the token bucket refills every second",
		"password reset flow uses a signed link",
		"sk-short",
		"commit 3f2a9c1 fixed it",
	} {
		if out, n := Mask(s); n != 0 {
			t.Errorf("false positive in %q -> %q", s, out)
		}
	}
}
