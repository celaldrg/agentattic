// Package redact masks credentials and personal data in transcript text
// before it is exported or shown with "mask secrets" on.
package redact

import "regexp"

type rule struct {
	name string
	re   *regexp.Regexp
	// group to replace; 0 replaces the whole match
	group int
}

var rules = []rule{
	{"private-key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----`), 0},
	{"anthropic-key", regexp.MustCompile(`sk-ant-[A-Za-z0-9_\-]{20,}`), 0},
	{"openai-key", regexp.MustCompile(`sk-(?:proj-|svcacct-)?[A-Za-z0-9_\-]{20,}`), 0},
	{"github-token", regexp.MustCompile(`(?:gh[pousr]_[A-Za-z0-9]{30,}|github_pat_[A-Za-z0-9_]{40,})`), 0},
	{"aws-access-key", regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`), 0},
	{"google-api-key", regexp.MustCompile(`AIza[0-9A-Za-z_\-]{35}`), 0},
	{"slack-token", regexp.MustCompile(`xox[abposr]-[A-Za-z0-9\-]{10,}`), 0},
	{"stripe-key", regexp.MustCompile(`(?:sk|rk)_(?:live|test)_[A-Za-z0-9]{16,}`), 0},
	{"jwt", regexp.MustCompile(`eyJ[A-Za-z0-9_\-]{8,}\.eyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}`), 0},
	{"bearer", regexp.MustCompile(`(?i)(bearer\s+)([A-Za-z0-9._\-~+/]{16,}=*)`), 2},
	{"url-credentials", regexp.MustCompile(`([a-z][a-z0-9+.\-]*://[^/\s:@]+:)([^@\s/]+)(@)`), 2},
	{"assignment", regexp.MustCompile(`(?i)((?:api[_-]?key|secret(?:[_-]?key)?|password|passwd|pwd|token|access[_-]?key|client[_-]?secret)["']?\s*[:=]\s*["']?)([^\s"',;]{6,})`), 2},
	{"email", regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`), 0},
}

// Mask replaces secrets with [REDACTED:<kind>] and returns the masked text
// and the number of replacements.
func Mask(s string) (string, int) {
	n := 0
	for _, r := range rules {
		label := "[REDACTED:" + r.name + "]"
		if r.group == 0 {
			s = r.re.ReplaceAllStringFunc(s, func(string) string { n++; return label })
			continue
		}
		s = r.re.ReplaceAllStringFunc(s, func(m string) string {
			sub := r.re.FindStringSubmatchIndex(m)
			if sub == nil || sub[2*r.group] < 0 {
				return m
			}
			n++
			return m[:sub[2*r.group]] + label + m[sub[2*r.group+1]:]
		})
	}
	return s, n
}

// String is Mask without the count.
func String(s string) string { out, _ := Mask(s); return out }
