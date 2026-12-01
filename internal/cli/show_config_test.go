package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/withworkspace/workspace/internal/workspace"
)

func TestConfigView(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("ws.toml", "[workspace]\norg = \"acme\"\n\n[repos.web]\n[repos.api]\ngroup = \"core\"\n[repos.notes]\n\n[crew]\nharness = \"claude\"\n")
	write("PROCESS.md", "# How we work\n")
	// web: a JavaScript app with no ws.repo.toml.
	write("repos/web/.ground/package.json", `{"scripts": {"dev": "vite", "test": "vitest"}}`)
	write("repos/web/.ground/pnpm-lock.yaml", "")
	write("repos/web/.ground/.env.example", "API_URL=\n")
	write("repos/web/.ground/docs/intro.md", "# Intro\n")
	// api: configured already.
	write("repos/api/.ground/ws.repo.toml", "[capsule]\nafter_create = \"go mod download\"\n\n[run.service.server]\ncommand = \"go run ./cmd/api\"\n\n[run.task.test]\ncommand = \"go test ./...\"\n")
	write("repos/api/.ground/go.mod", "module api\n")
	// notes isn't cloned.

	ws := &workspace.Workspace{Root: root, RepoNames: []string{"api", "notes", "web"}, RepoGroups: map[string]string{"api": "core"}}
	out := configView(ws).render(false, false)
	for _, want := range []string{
		"- ws.toml (" + filepath.Join(root, "ws.toml") + ") says: workspace, repos (3), crew.",
		"- ws.local.toml isn't there",
		"- Neither file says: [missions], [agents], [groups],",
		"has process PROCESS.md; no guide, skills, PR guide",
		"### Repos (3)",
		"- api (group core): repos/api/.ground",
		"  ws.repo.toml says: capsule, run; services server; tasks test (not cached: no inputs).",
		"  Signs: go.mod.",
		"- notes: not cloned here",
		"- web: repos/web/.ground",
		"  No ws.repo.toml.",
		"  Signs: package.json (scripts: dev, test), pnpm-lock.yaml, .env.example, docs/.",
		"# The guide to setting ws up", // after
		"- `run.task.<name>.inputs`:",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("ws show config is missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Signs: package.json (scripts: dev, test), pnpm-lock.yaml, .env.example, docs/, ") {
		t.Errorf("a sign that isn't there:\n%s", out)
	}
}

// A repo's task list marks the tasks that aren't cached when they're run:
// one with no inputs, one that needs a run up, and one run after either.
func TestConfigViewMarksUncachedTasks(t *testing.T) {
	root := t.TempDir()
	ground := filepath.Join(root, "repos", "web", ".ground")
	if err := os.MkdirAll(ground, 0o755); err != nil {
		t.Fatal(err)
	}
	toml := `[run.service.server]
command = "pnpm dev --port {port}"

[run.task.build]
command = "pnpm build"
inputs = ["src"]
outputs = ["dist"]

[run.task.test]
command = "pnpm test"
inputs = ["src"]
after = ["build"]

[run.task.lint]
command = "pnpm lint"

[run.task.e2e]
command = "pnpm e2e"
inputs = ["e2e"]
needs.server = {}

[run.task.cover]
command = "pnpm cover"
inputs = ["src"]
after = ["build", "lint"]
`
	if err := os.WriteFile(filepath.Join(ground, "ws.repo.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	ws := &workspace.Workspace{Root: root, RepoNames: []string{"web"}}
	out := configView(ws).render(false, false)
	want := "  ws.repo.toml says: run; services server; tasks build, cover (not cached: after lint, which isn't), e2e (not cached: needs server up), lint (not cached: no inputs), test."
	if !strings.Contains(out, want) {
		t.Errorf("ws show config is missing %q:\n%s", want, out)
	}
}

func TestPackageScriptsAreCapped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "package.json")
	var b strings.Builder
	b.WriteString(`{"scripts": {`)
	for i := range maxScripts + 3 {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`"s` + string(rune('a'+i)) + `": "x"`)
	}
	b.WriteString("}}")
	os.WriteFile(path, []byte(b.String()), 0o644)
	got := packageScripts(path)
	if len(got) != maxScripts+1 || got[maxScripts] != "3 more" {
		t.Errorf("packageScripts = %v", got)
	}
}
