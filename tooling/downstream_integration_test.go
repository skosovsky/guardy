//go:build integration

package tooling_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/mod/modfile"
)

type peerSelection struct {
	Release string `json:"release"`
	Sources map[string]struct {
		Repository string `json:"repository"`
		Revision   string `json:"revision"`
	} `json:"sources"`
	Published map[string]string `json:"published"`
}

func copyTree(t *testing.T, source, target string) {
	t.Helper()
	err := filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if relative != "." && (strings.HasPrefix(entry.Name(), ".") || entry.Name() == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type().IsRegular() {
			write(t, filepath.Join(target, relative), read(t, path))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestIntegrationDownstreamSelections(t *testing.T) {
	// Arrange: retain exact source and published peers from the existing compatibility contract.
	root := repoRoot(t)
	selection := peerPlan(t, root)
	for _, mode := range []string{"sources", "local", "published"} {
		t.Run(mode, func(t *testing.T) { checkIntegrationDownstreamSelections(t, mode, root, selection) })
	}
}

func checkIntegrationDownstreamSelections(t *testing.T, mode string, root string, selection peerSelection) {
	t.Helper()
	env := []string{
		"GOENV=off",
		"GOPRIVATE=",
		"GONOPROXY=none",
		"GONOSUMDB=none",
		"GOSUMDB=sum.golang.org",
		"GOPROXY=https://proxy.golang.org",
		"GOFLAGS=-modcacherw",
		"GOWORK=off",
		"GOMODCACHE=" + filepath.Join(t.TempDir(), "modules"),
	}
	if mode == "published" {
		checkHistoricalDownstream(t, env)
		return
	}
	source := sourceSnapshot(t, root)
	target := filepath.Join(source, "integration/downstream")
	configureOwnDependencies(t, target, source, env)
	if mode == "sources" {
		for name, peer := range selection.Sources {
			checkout := filepath.Join(t.TempDir(), name)
			command(t, root, env, "git", "clone", "--quiet", "--no-checkout", peer.Repository, checkout)
			command(t, checkout, env, "git", "checkout", "--quiet", "--detach", peer.Revision)
			if actual := command(t, checkout, env, "git", "rev-parse", "HEAD"); actual != peer.Revision {
				t.Fatalf("peer revision: %s", actual)
			}
			data, err := modfile.Parse("go.mod", read(t, filepath.Join(checkout, "go.mod")), nil)
			if err != nil {
				t.Fatal(err)
			}
			if data.Module.Mod.Path != "github.com/skosovsky/"+name {
				t.Fatal("unexpected peer module")
			}
			command(t, target, env, "go", "mod", "edit", "-replace="+data.Module.Mod.Path+"="+checkout)
			if got := command(
				t,
				target,
				env,
				"go",
				"list",
				"-mod=mod",
				"-m",
				"-f",
				"{{.Dir}}",
				data.Module.Mod.Path,
			); got != checkout {
				t.Fatal("source not selected", got)
			}
			t.Logf("source %s %s", name, peer.Revision)
		}
	}
	command(t, target, env, "go", "mod", "download", "all")
	graph := command(t, target, env, "go", "list", "-m", "-json", "all")
	t.Log(graph)
	checkLocalSelection(t, target, source, env)
	if mode == "local" {
		checkPeerVersions(t, target, env, selection.Published)
	}
	runDownstream(t, target, env, true)
}

func checkHistoricalDownstream(t *testing.T, env []string) {
	t.Helper()
	// Use the original module's source, tests and dependency pins as a single historical control.
	target := t.TempDir()
	env = append(env, "GONOSUMDB=", "GOPRIVATE=", "GOSUMDB=sum.golang.org", "GOPROXY=https://proxy.golang.org")
	data := command(
		t,
		target,
		env,
		"go",
		"mod",
		"download",
		"-json",
		"github.com/skosovsky/guardy/integration/downstream@v0.14.3",
	)
	var published struct {
		Dir string `json:"Dir"`
		Sum string `json:"Sum"`
	}
	if err := json.Unmarshal([]byte(data), &published); err != nil {
		t.Fatal(err)
	}
	if published.Dir == "" || published.Sum != "h1:yiTYYLb/tt8GnTu3aWQAqrtIneUitN+WhCvnyFEPB88=" {
		t.Fatal("unexpected downstream v0.14.3 archive")
	}
	copyTree(t, published.Dir, target)
	expected := map[string]string{
		"github.com/skosovsky/guardy":                "v0.14.3",
		"github.com/skosovsky/guardy/ext/jsonschema": "v0.14.3",
		"github.com/skosovsky/prompty":               "v0.15.0",
		"github.com/skosovsky/toolsy":                "v0.18.0",
	}
	if err := validatePublishedSelection(read(t, filepath.Join(target, "go.mod")), expected); err != nil {
		t.Fatal(err)
	}
	command(t, target, env, "go", "mod", "download", "all")
	graph := command(t, target, env, "go", "list", "-mod=readonly", "-m", "-json", "all")
	// The verified historical ZIP is itself the main module and has no selected version.
	expected[guardRoot+"/integration/downstream"] = ""
	expected[guardRoot+"/ext/jsonredact"] = "v0.14.3"
	if err := verifyGraph(graph, expected, nil); err != nil {
		t.Fatal(err)
	}
	t.Log(graph)
	command(t, target, env, "go", "mod", "verify")
	runDownstream(t, target, env, false)
}

func checkPeerVersions(t *testing.T, target string, env []string, expected map[string]string) {
	t.Helper()
	for path, version := range expected {
		actual := command(t, target, env, "go", "list", "-m", "-f", "{{.Version}}{{if .Replace}} replaced{{end}}", path)
		if actual != version {
			t.Fatalf("%s resolved to %q, want %q", path, actual, version)
		}
		t.Log(path, actual)
	}
}

func checkLocalSelection(t *testing.T, target, source string, env []string) {
	t.Helper()
	graph := command(t, target, env, "go", "list", "-m", "-f", "{{.Path}} {{.Dir}}", "all")
	for line := range strings.SplitSeq(graph, "\n") {
		name, dir, _ := strings.Cut(line, " ")
		if isOwnModule(name) {
			want := filepath.Join(source, strings.TrimPrefix(name, "github.com/skosovsky/guardy"))
			actual, actualErr := os.Stat(dir)
			expected, expectedErr := os.Stat(want)
			if actualErr != nil || expectedErr != nil || !os.SameFile(actual, expected) {
				t.Fatalf("wrong local module %s: %s, want %s", name, dir, want)
			}
		}
	}
}

func runDownstream(t *testing.T, target string, env []string, current bool) {
	t.Helper()
	// Assert: failures propagate; ordinary unit/example tests do not replace these suites.
	output := command(
		t,
		target,
		env,
		"go",
		"test",
		"-mod=readonly",
		"-race",
		"-count=1",
		"-tags=integration,e2e",
		"-run=^Test(Integration|E2E)",
		"-v",
		"./...",
	)
	t.Log(output)
	if current && !strings.Contains(output, "--- PASS: TestIntegrationBinderRejectsAdditionalFinal ") {
		t.Fatal("current binder test missing")
	}
}

// Include transitive modules pulled in by peers as well as direct requirements.
func configureOwnDependencies(t *testing.T, target, source string, env []string) {
	t.Helper()
	path := filepath.Join(target, "go.mod")
	manifest, err := modfile.Parse("go.mod", read(t, path), nil)
	if err != nil {
		t.Fatal(err)
	}
	dirs := command(t, source, env, "make", "--no-print-directory", "-s", "modules")
	for dir := range strings.FieldsSeq(dirs) {
		base := filepath.Join(source, dir)
		name := modfile.ModulePath(read(t, filepath.Join(base, "go.mod")))
		if !isOwnModule(name) {
			t.Fatalf("unexpected module %q", name)
		}
		if name == manifest.Module.Mod.Path {
			continue
		}
		if err = manifest.AddReplace(name, "", base, ""); err != nil {
			t.Fatal(err)
		}
	}
	data, err := manifest.Format()
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, data)
}
