package skill

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"path"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/X9st/TianFaSRC/internal/task"
	builtinskills "github.com/X9st/TianFaSRC/skills"
)

const srcHuntRoot = "src-hunt"

// KBSectionHit represents one Markdown section matched by BM25 search.
type KBSectionHit struct {
	Path      string  `json:"path"`
	Heading   string  `json:"heading"`
	StartLine int     `json:"start_line"`
	EndLine   int     `json:"end_line"`
	LineCount int     `json:"line_count"`
	Score     float64 `json:"score"`
	Preview   string  `json:"preview"`
}

// KBHeading represents an outline item in a knowledge-base document.
type KBHeading struct {
	Heading string `json:"heading"`
	Line    int    `json:"line"`
}

// KBReadResult is the line-numbered slice returned by ReadKB.
type KBReadResult struct {
	Path       string      `json:"path"`
	StartLine  int         `json:"start_line"`
	EndLine    int         `json:"end_line"`
	TotalLines int         `json:"total_lines"`
	Truncated  bool        `json:"truncated"`
	Content    string      `json:"content"`
	Outline    []KBHeading `json:"outline,omitempty"`
}

// CorpusEntry is one structured learned record from 知识库/语料库/*.jsonl.
type CorpusEntry struct {
	Type      string   `json:"type"`
	Tags      []string `json:"tags"`
	Value     string   `json:"value"`
	Notes     string   `json:"notes,omitempty"`
	Source    string   `json:"source,omitempty"`
	CreatedAt string   `json:"created_at,omitempty"`
	File      string   `json:"file"`
}

// CorpusHit is a scored corpus record returned by QueryCorpus.
type CorpusHit struct {
	CorpusEntry
	Score float64 `json:"score"`
}

type indexedSection struct {
	path      string
	heading   string
	startLine int
	endLine   int
	preview   string
	tf        map[string]float64
	docLen    float64
}

type indexedCorpus struct {
	entry  CorpusEntry
	tf     map[string]float64
	docLen float64
}

var (
	kbOnce       sync.Once
	kbSections   []indexedSection
	kbDF         map[string]int
	kbAvgDocLen  float64
	kbTotalFiles int
	kbInitErr    error

	corpusOnce   sync.Once
	corpusItems  []indexedCorpus
	corpusDF     map[string]int
	corpusAvgLen float64
	corpusErr    error
)

func ensureKBIndex() error {
	kbOnce.Do(func() {
		kbDF = make(map[string]int)
		var totalLen float64
		err := fs.WalkDir(builtinskills.FS, srcHuntRoot, func(fullPath string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
				return nil
			}
			raw, err := fs.ReadFile(builtinskills.FS, fullPath)
			if err != nil {
				return err
			}
			kbTotalFiles++
			relPath := strings.TrimPrefix(fullPath, srcHuntRoot+"/")
			sections := splitMarkdownSections(relPath, string(raw))
			for _, sec := range sections {
				kbSections = append(kbSections, sec)
				totalLen += sec.docLen
				for term := range sec.tf {
					kbDF[term]++
				}
			}
			return nil
		})
		if err != nil {
			kbInitErr = err
			return
		}
		if len(kbSections) > 0 {
			kbAvgDocLen = totalLen / float64(len(kbSections))
		}
	})
	return kbInitErr
}

func splitMarkdownSections(relPath, content string) []indexedSection {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(content, "\n")
	type rawSec struct {
		heading string
		start   int
		lines   []string
	}
	var rawSecs []rawSec
	cur := rawSec{heading: path.Base(relPath), start: 1}
	inFence := false
	for idx, line := range lines {
		lineNo := idx + 1
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
		}
		if !inFence && (strings.HasPrefix(trimmed, "# ") || strings.HasPrefix(trimmed, "## ") || strings.HasPrefix(trimmed, "### ")) {
			if len(cur.lines) > 0 && strings.TrimSpace(strings.Join(cur.lines, "")) != "" {
				rawSecs = append(rawSecs, cur)
			}
			cur = rawSec{
				heading: strings.TrimSpace(strings.TrimLeft(trimmed, "#")),
				start:   lineNo,
				lines:   []string{line},
			}
			continue
		}
		cur.lines = append(cur.lines, line)
	}
	if len(cur.lines) > 0 && strings.TrimSpace(strings.Join(cur.lines, "")) != "" {
		rawSecs = append(rawSecs, cur)
	}

	out := make([]indexedSection, 0, len(rawSecs))
	pathTokens := tokenizeBM25(relPath)
	for _, s := range rawSecs {
		endLine := s.start + len(s.lines) - 1
		bodyText := strings.Join(s.lines, "\n")
		tf := make(map[string]float64)
		var docLen float64
		for _, tok := range pathTokens {
			tf[tok] += 3.0
			docLen += 3.0
		}
		for _, tok := range tokenizeBM25(s.heading) {
			tf[tok] += 2.5
			docLen += 2.5
		}
		for _, tok := range tokenizeBM25(bodyText) {
			tf[tok] += 1.0
			docLen += 1.0
		}
		preview := cleanPreview(bodyText, 180)
		out = append(out, indexedSection{
			path:      relPath,
			heading:   s.heading,
			startLine: s.start,
			endLine:   endLine,
			preview:   preview,
			tf:        tf,
			docLen:    docLen,
		})
	}
	return out
}

func cleanPreview(text string, maxRunes int) string {
	collapsed := strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(collapsed) <= maxRunes {
		return collapsed
	}
	runes := []rune(collapsed)
	return string(runes[:maxRunes]) + "…"
}

// tokenizeBM25 extracts lowercase ASCII identifiers plus CJK unigrams and CJK
// bigrams so both English terms ("graphql", "403", "idor", "shiro") and Chinese
// phrases ("鉴权地图", "缓存投毒", "幂等假成功") achieve high precision without external dictionaries.
func tokenizeBM25(text string) []string {
	lower := strings.ToLower(text)
	tokens := make([]string, 0, 32)
	var asciiBuf strings.Builder
	var cjkRun []rune

	flushASCII := func() {
		if asciiBuf.Len() >= 2 {
			full := asciiBuf.String()
			tokens = append(tokens, full)
			if strings.ContainsAny(full, "-_") {
				for _, part := range strings.FieldsFunc(full, func(c rune) bool { return c == '-' || c == '_' }) {
					if len(part) >= 2 {
						tokens = append(tokens, part)
					}
				}
			}
		}
		asciiBuf.Reset()
	}
	flushCJK := func() {
		if len(cjkRun) == 1 {
			tokens = append(tokens, string(cjkRun[0]))
		} else if len(cjkRun) >= 2 {
			for i := 0; i < len(cjkRun); i++ {
				tokens = append(tokens, string(cjkRun[i]))
				if i+1 < len(cjkRun) {
					tokens = append(tokens, string(cjkRun[i:i+2]))
				}
			}
		}
		cjkRun = cjkRun[:0]
	}

	for _, r := range lower {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-':
			flushCJK()
			asciiBuf.WriteRune(r)
		case unicode.Is(unicode.Han, r):
			flushASCII()
			cjkRun = append(cjkRun, r)
		default:
			flushASCII()
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	return tokens
}

// KBStats returns total embedded markdown documents and indexed sections in src-hunt.
func KBStats() (files int, sections int, corpora int, err error) {
	if err := ensureKBIndex(); err != nil {
		return 0, 0, 0, err
	}
	if err := ensureCorpusIndex(); err != nil {
		return 0, 0, 0, err
	}
	return kbTotalFiles, len(kbSections), len(corpusItems), nil
}

// SearchKB performs Okapi BM25 section-level retrieval across all src-hunt
// knowledge base documents, rules, checklists, attack chains, and payload guides.
func SearchKB(query string, limit int) ([]KBSectionHit, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, task.ErrInvalid
	}
	if limit <= 0 {
		limit = 8
	}
	if limit > 20 {
		limit = 20
	}
	if err := ensureKBIndex(); err != nil {
		return nil, err
	}
	qTokens := uniqueTokens(tokenizeBM25(query))
	if len(qTokens) == 0 {
		return nil, nil
	}

	const (
		k1 = 1.5
		b  = 0.75
	)
	nDocs := float64(len(kbSections))
	hits := make([]KBSectionHit, 0, 16)
	for _, sec := range kbSections {
		var score float64
		for _, qt := range qTokens {
			tf := sec.tf[qt]
			if tf <= 0 {
				continue
			}
			df := float64(kbDF[qt])
			idf := math.Log(1.0 + (nDocs-df+0.5)/(df+0.5))
			norm := tf * (k1 + 1.0) / (tf + k1*(1.0-b+b*(sec.docLen/math.Max(1.0, kbAvgDocLen))))
			score += idf * norm
		}
		if score > 0 {
			hits = append(hits, KBSectionHit{
				Path:      sec.path,
				Heading:   sec.heading,
				StartLine: sec.startLine,
				EndLine:   sec.endLine,
				LineCount: sec.endLine - sec.startLine + 1,
				Score:     math.Round(score*100) / 100,
				Preview:   sec.preview,
			})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Path < hits[j].Path
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

// ReadKB reads a bounded line range (max 250 lines per call) from any file inside
// the embedded src-hunt skill bundle.
func ReadKB(docPath string, startLine, endLine int) (KBReadResult, error) {
	cleaned := strings.TrimSpace(strings.ReplaceAll(docPath, "\\", "/"))
	cleaned = strings.TrimPrefix(cleaned, "/")
	cleaned = strings.TrimPrefix(cleaned, srcHuntRoot+"/")
	cleaned = strings.TrimPrefix(cleaned, "skills/skill/")
	cleaned = path.Clean(cleaned)
	if cleaned == "" || cleaned == "." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return KBReadResult{}, task.ErrInvalid
	}
	fullPath := srcHuntRoot + "/" + cleaned
	raw, err := fs.ReadFile(builtinskills.FS, fullPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return KBReadResult{}, fmt.Errorf("%w: 未找到知识库文件 %s（可先用 skill.kb_search 检索准确路径）", task.ErrNotFound, cleaned)
		}
		return KBReadResult{}, err
	}

	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	total := len(lines)
	if startLine <= 0 {
		startLine = 1
	}
	if startLine > total {
		startLine = total
	}
	if endLine <= 0 {
		endLine = startLine + 119
	}
	const maxWindow = 250
	truncated := false
	if endLine-startLine+1 > maxWindow {
		endLine = startLine + maxWindow - 1
		truncated = true
	}
	if endLine > total {
		endLine = total
	}
	if endLine < total {
		truncated = true
	}

	var b strings.Builder
	for i := startLine; i <= endLine; i++ {
		fmt.Fprintf(&b, "%4d: %s\n", i, lines[i-1])
	}

	var outline []KBHeading
	if strings.HasSuffix(strings.ToLower(cleaned), ".md") && total > 120 {
		inFence := false
		for idx, line := range lines {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "```") {
				inFence = !inFence
			}
			if !inFence && (strings.HasPrefix(t, "# ") || strings.HasPrefix(t, "## ")) {
				outline = append(outline, KBHeading{Heading: t, Line: idx + 1})
				if len(outline) >= 40 {
					break
				}
			}
		}
	}

	return KBReadResult{
		Path:       cleaned,
		StartLine:  startLine,
		EndLine:    endLine,
		TotalLines: total,
		Truncated:  truncated,
		Content:    b.String(),
		Outline:    outline,
	}, nil
}

func ensureCorpusIndex() error {
	corpusOnce.Do(func() {
		corpusDF = make(map[string]int)
		corpusDir := srcHuntRoot + "/知识库/语料库"
		entries, err := fs.ReadDir(builtinskills.FS, corpusDir)
		if err != nil {
			corpusErr = err
			return
		}
		var totalLen float64
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
				continue
			}
			raw, err := fs.ReadFile(builtinskills.FS, corpusDir+"/"+entry.Name())
			if err != nil {
				corpusErr = err
				return
			}
			scanner := bufio.NewScanner(bytes.NewReader(raw))
			scanner.Buffer(make([]byte, 64<<10), 1<<20)
			for scanner.Scan() {
				line := bytes.TrimSpace(scanner.Bytes())
				if len(line) == 0 {
					continue
				}
				var item CorpusEntry
				if json.Unmarshal(line, &item) != nil || item.Value == "" {
					continue
				}
				item.File = entry.Name()
				tf := make(map[string]float64)
				var dLen float64
				for _, tag := range item.Tags {
					for _, tok := range tokenizeBM25(tag) {
						tf[tok] += 2.5
						dLen += 2.5
					}
				}
				for _, tok := range tokenizeBM25(item.Type) {
					tf[tok] += 2.0
					dLen += 2.0
				}
				for _, tok := range tokenizeBM25(item.Value + " " + item.Notes) {
					tf[tok] += 1.0
					dLen += 1.0
				}
				for term := range tf {
					corpusDF[term]++
				}
				totalLen += dLen
				corpusItems = append(corpusItems, indexedCorpus{entry: item, tf: tf, docLen: dLen})
			}
		}
		if len(corpusItems) > 0 {
			corpusAvgLen = totalLen / float64(len(corpusItems))
		}
	})
	return corpusErr
}

// QueryCorpus searches the 397 structured JSONL corpus records (negatives,
// framework_fingerprints, methodologies, evidence_rules, api_paths, parameters,
// crypto_patterns, remediation_patterns).
func QueryCorpus(query, kind string, limit int) ([]CorpusHit, error) {
	query = strings.TrimSpace(query)
	kind = strings.ToLower(strings.TrimSpace(kind))
	if query == "" && kind == "" {
		return nil, task.ErrInvalid
	}
	if limit <= 0 {
		limit = 8
	}
	if limit > 25 {
		limit = 25
	}
	if err := ensureCorpusIndex(); err != nil {
		return nil, err
	}
	qTokens := uniqueTokens(tokenizeBM25(query))
	const (
		k1 = 1.5
		b  = 0.75
	)
	nDocs := float64(len(corpusItems))
	hits := make([]CorpusHit, 0, 16)
	for _, item := range corpusItems {
		if kind != "" && !strings.Contains(strings.ToLower(item.entry.Type), kind) && !strings.Contains(strings.ToLower(item.entry.File), kind) {
			continue
		}
		if len(qTokens) == 0 {
			hits = append(hits, CorpusHit{CorpusEntry: item.entry, Score: 1.0})
			continue
		}
		var score float64
		for _, qt := range qTokens {
			tf := item.tf[qt]
			if tf <= 0 {
				continue
			}
			df := float64(corpusDF[qt])
			idf := math.Log(1.0 + (nDocs-df+0.5)/(df+0.5))
			norm := tf * (k1 + 1.0) / (tf + k1*(1.0-b+b*(item.docLen/math.Max(1.0, corpusAvgLen))))
			score += idf * norm
		}
		if score > 0 {
			hits = append(hits, CorpusHit{
				CorpusEntry: item.entry,
				Score:       math.Round(score*100) / 100,
			})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		return hits[i].Score > hits[j].Score
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

func uniqueTokens(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, tok := range in {
		if !seen[tok] {
			seen[tok] = true
			out = append(out, tok)
		}
	}
	return out
}
