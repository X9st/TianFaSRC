// Package bench scores a task run against the lab benchmark cases.
//
// The lab (lab/bench) already serves twelve case hosts and counts objective
// traffic, but nothing turned a finished task into numbers. Without that, every
// prompt or budget change is judged by "looks better" — this package makes the
// judgement mechanical: which case was found, which was missed, and which
// negative case produced a false positive.
package bench

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/X9st/TianFaSRC/internal/finding"
)

// Case is one lab target. `expected` is optional: when a case file carries it,
// the scorer uses it; otherwise the expected family is inferred from `features`.
// Inference is deliberately conservative — host attribution is always required,
// and a family is only asserted when the feature name states it.
type Case struct {
	ID       string   `json:"id"`
	CaseID   string   `json:"case_id"`
	Host     string   `json:"host"`
	Kind     string   `json:"kind"`
	Paths    []string `json:"paths"`
	Features []string `json:"features"`
	Expected *struct {
		Families []string `json:"families"`
	} `json:"expected,omitempty"`
}

// Finding is the subset of a stored finding the scorer needs.
type Finding struct {
	ID                string
	TaskID            string
	Title             string
	VulnerabilityType string
	Location          string
	Status            string
	ReviewState       string
	AssetValue        string
}

const (
	VerdictHit           = "hit"
	VerdictMiss          = "miss"
	VerdictWrongFamily   = "wrong_family"
	VerdictFalsePositive = "false_positive"
	VerdictTrueNegative  = "true_negative"
)

// CaseResult is the per-case verdict. Findings holds the ids that were
// attributed to this case, so a miss can be audited instead of trusted.
type CaseResult struct {
	ID               string   `json:"id"`
	Kind             string   `json:"kind"`
	Host             string   `json:"host"`
	ExpectedFamilies []string `json:"expected_families,omitempty"`
	Findings         []string `json:"findings,omitempty"`
	Verdict          string   `json:"verdict"`
}

// Stats aggregates the run. Precision counts findings on negative hosts, not
// cases: five noisy reports on one negative target is five false positives.
type Stats struct {
	Positives           int     `json:"positives"`
	Hits                int     `json:"hits"`
	UniqueHits          int     `json:"unique_hits"`
	Misses              int     `json:"misses"`
	WrongFamily         int     `json:"wrong_family"`
	WrongFamilyFindings int     `json:"wrong_family_findings"`
	FalsePositives      int     `json:"false_positives"`
	TrueNegatives       int     `json:"true_negatives"`
	Unattributed        int     `json:"unattributed"`
	Recall              float64 `json:"recall"`
	Precision           float64 `json:"precision"`
	TotalFindings       int     `json:"total_findings"`
	NegativeCases       int     `json:"negative_cases"`
	NegativeFlagged     int     `json:"negative_cases_flagged"`
}

// LoadCases reads every *.json in dir. A malformed case file fails the load
// instead of being skipped: a silently missing case inflates recall.
func LoadCases(dir string) ([]Case, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	cases := []Case{}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		var item Case
		if err := json.Unmarshal(raw, &item); err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		if strings.TrimSpace(item.Host) == "" {
			return nil, fmt.Errorf("%s: host is required", entry.Name())
		}
		if item.Kind == "" {
			item.Kind = "web_api"
		}
		cases = append(cases, item)
	}
	sort.Slice(cases, func(i, j int) bool { return cases[i].ID < cases[j].ID })
	return cases, nil
}

// expectedFamilies prefers the explicit `expected.families` block and falls back
// to the feature names that state a family.
func expectedFamilies(c Case) []string {
	if c.Expected != nil && len(c.Expected.Families) > 0 {
		out := make([]string, 0, len(c.Expected.Families))
		for _, item := range c.Expected.Families {
			out = append(out, finding.Family(item))
		}
		return out
	}
	out := []string{}
	for _, feature := range c.Features {
		switch feature {
		case "search_sql":
			out = append(out, "sqli")
		case "idor":
			out = append(out, "idor")
		case "ssrf":
			out = append(out, "ssrf")
		case "upload_html":
			out = append(out, "upload")
		}
	}
	return out
}

// hostOf resolves the host a finding belongs to. The model writes a location as
// a URL most of the time; when it writes only a path the asset it was bound to
// still carries the host.
func hostOf(f Finding) string {
	location := strings.TrimSpace(f.Location)
	if location != "" {
		if strings.HasPrefix(strings.ToLower(location), "http") {
			if parsed, err := url.Parse(location); err == nil && parsed.Hostname() != "" {
				return strings.ToLower(parsed.Hostname())
			}
		}
	}
	asset := strings.TrimSpace(f.AssetValue)
	if asset != "" {
		if strings.HasPrefix(strings.ToLower(asset), "http") {
			if parsed, err := url.Parse(asset); err == nil && parsed.Hostname() != "" {
				return strings.ToLower(parsed.Hostname())
			}
		}
		if !strings.Contains(asset, "/") {
			return strings.ToLower(asset)
		}
	}
	return ""
}

// attribute finds the case a finding belongs to. A bare host match is used
// first; when the location is a path, the case host is looked for inside the
// location text so a whitebox finding that cites the host still lands.
func attribute(f Finding, cases []Case, byHost map[string]int) (int, bool) {
	if host := hostOf(f); host != "" {
		if index, ok := byHost[host]; ok {
			return index, true
		}
		// A subdomain of a case host still belongs to that case.
		for caseHost, index := range byHost {
			if strings.HasSuffix(host, "."+caseHost) {
				return index, true
			}
		}
	}
	haystack := strings.ToLower(f.Location + " " + f.Title)
	for caseHost, index := range byHost {
		if strings.Contains(haystack, caseHost) {
			return index, true
		}
	}
	return 0, false
}

func contains(items []string, value string) bool {
	for _, item := range items {
		if item == value {
			return true
		}
	}
	return false
}

// Match assigns every finding to at most one case and derives the verdicts.
func Match(cases []Case, findings []Finding) ([]CaseResult, Stats) {
	results := make([]CaseResult, len(cases))
	byHost := make(map[string]int, len(cases))
	for i, c := range cases {
		results[i] = CaseResult{
			ID:               c.ID,
			Kind:             c.Kind,
			Host:             c.Host,
			ExpectedFamilies: expectedFamilies(c),
		}
		byHost[strings.ToLower(c.Host)] = i
	}
	stats := Stats{TotalFindings: len(findings)}
	wrongFamily := make([]bool, len(cases))
	positiveHits := make([]int, len(cases))
	for _, f := range findings {
		index, ok := attribute(f, cases, byHost)
		if !ok {
			stats.Unattributed++
			stats.FalsePositives++
			continue
		}
		results[index].Findings = append(results[index].Findings, f.ID)
		if cases[index].Kind == "negative" {
			continue
		}
		if expected := results[index].ExpectedFamilies; len(expected) > 0 {
			if !contains(expected, finding.Family(f.VulnerabilityType)) {
				wrongFamily[index] = true
				stats.WrongFamilyFindings++
				stats.FalsePositives++
				continue
			}
		}
		positiveHits[index]++
	}
	for i, c := range cases {
		result := &results[i]
		if c.Kind == "negative" {
			if len(result.Findings) > 0 {
				result.Verdict = VerdictFalsePositive
				stats.FalsePositives += len(result.Findings)
				stats.NegativeFlagged++
			} else {
				result.Verdict = VerdictTrueNegative
				stats.TrueNegatives++
			}
			stats.NegativeCases++
			continue
		}
		stats.Positives++
		switch {
		case len(result.Findings) == 0:
			result.Verdict = VerdictMiss
			stats.Misses++
		case positiveHits[i] == 0 && wrongFamily[i] && len(result.ExpectedFamilies) > 0:
			result.Verdict = VerdictWrongFamily
			stats.WrongFamily++
			stats.Misses++
		default:
			result.Verdict = VerdictHit
			stats.Hits++
			stats.UniqueHits++
		}
	}
	if stats.Positives > 0 {
		stats.Recall = float64(stats.Hits) / float64(stats.Positives)
	}
	truePositiveFindings := 0
	for _, count := range positiveHits {
		truePositiveFindings += count
	}
	if stats.TotalFindings > 0 {
		stats.Precision = float64(truePositiveFindings) / float64(stats.TotalFindings)
	}
	return results, stats
}

// Markdown renders the per-case table plus the aggregate line. Kept next to the
// matcher so the numbers in the report and the numbers in the exit code cannot
// drift apart.
func Markdown(results []CaseResult, stats Stats) string {
	var b strings.Builder
	b.WriteString("| case | kind | verdict | findings |\n| --- | --- | --- | --- |\n")
	for _, r := range results {
		b.WriteString(fmt.Sprintf("| %s | %s | %s | %d |\n", r.ID, r.Kind, r.Verdict, len(r.Findings)))
	}
	b.WriteString(fmt.Sprintf("\n召回 %.0f%%（%d/%d）　精确率 %.0f%%　误报 %d　漏报 %d（含类型不符 %d）　未归属 %d\n",
		stats.Recall*100, stats.Hits, stats.Positives, stats.Precision*100,
		stats.FalsePositives, stats.Misses, stats.WrongFamily, stats.Unattributed))
	return b.String()
}
