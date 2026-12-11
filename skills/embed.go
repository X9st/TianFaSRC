package builtinskills

import "embed"

// FS embeds the built-in skill bundles: the full src-hunt package (SKILL.md,
// AGENTS.md, 知识库/**, rules/**, scripts/**, bin/**, mcp-servers/**) and the
// binary-analysis playbook. Each directory must be listed explicitly; embed does
// not expand wildcards over directories, so a new skill that is not added here
// silently never reaches Builtins().
//
//go:embed all:src-hunt all:binary-analysis
var FS embed.FS
