package tooling_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func makeFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, path := range []string{"Makefile", "scripts/check.py", "scripts/testsource.go"} {
		write(t, filepath.Join(root, path), read(t, filepath.Join(repoRoot(t), path)))
	}
	write(t, filepath.Join(root, "go.mod"), []byte("module example.invalid/root\n"))
	return root
}

func TestMakeDiscoversModules(t *testing.T) {
	// Arrange: new modules need no registry or Git staging; hidden/vendor trees are excluded.
	root := makeFixture(t)
	for _, dir := range []string{"adapters/new", "examples/new", ".cache/ignored", "vendor/ignored", "adapters/new/vendor/ignored"} {
		write(t, filepath.Join(root, dir, "go.mod"), []byte("module example.invalid/fixture\n"))
	}
	// Act.
	actual := command(t, root, nil, "make", "--no-print-directory", "-s", "modules")
	// Assert.
	if actual != ".\nadapters/new\nexamples/new" {
		t.Fatalf("discovered modules: %q", actual)
	}
}

func TestMakePropagatesToolFailures(t *testing.T) {
	for _, target := range []string{"test", "lint"} {
		t.Run(target, func(t *testing.T) {
			// Arrange: use the actual Make recipes with a failing tool.
			root := makeFixture(t)
			cmd := exec.CommandContext(t.Context(), "make", target)
			cmd.Dir = root
			cmd.Env = makeToolPath(t, root, "#!/bin/sh\nexit 1\n")
			// Act.
			out, err := cmd.CombinedOutput()
			// Assert.
			if err == nil {
				t.Fatalf("%s swallowed failure: %s", target, out)
			}
		})
	}
}

func TestMakeLintRejectsFormattingDiff(t *testing.T) {
	// Arrange: the pinned formatter returns a nonzero status when formatting differs.
	root := makeFixture(t)
	tool := filepath.Join(root, "golangci-lint")
	write(t, tool, []byte("#!/bin/sh\nif [ \"$1\" = fmt ]; then echo 'formatting differs'; exit 1; fi\n"))
	if err := os.Chmod(tool, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "make", "lint")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "PATH="+root+string(os.PathListSeparator)+os.Getenv("PATH"))
	// Act.
	out, err := cmd.CombinedOutput()
	// Assert.
	if err == nil || !strings.Contains(string(out), "formatting differs") {
		t.Fatalf("format gate: %v %s", err, out)
	}
}

func TestFuzzCampaigns(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{true: "stop", false: "complete"}[fail], func(t *testing.T) {
			// Arrange. Let Go discover the real targets and intercept only the 30-second campaigns.
			root := makeFixture(t)
			write(t, filepath.Join(root, "fuzz_test.go"), []byte(`package fixture
import "testing"
func FuzzOne(f *testing.F) {}
func FuzzТекст(f *testing.F) {}
`))
			tool := filepath.Join(root, "go")
			write(t, tool, []byte(`#!/bin/sh
for arg do
 case "$arg" in
 -fuzz=*)
 echo "$*" >> calls
 test "$FAIL" != true || exit 7
 name=${arg#-fuzz=^}
 printf '{"Action":"pass","Package":"example.invalid/root","Test":"%s"}\n' "${name%?}"
 exit 0 ;;
 esac
done
exec "$REAL_GO" "$@"
`))
			if err := os.Chmod(tool, 0700); err != nil {
				t.Fatal(err)
			}
			realGo, err := exec.LookPath("go")
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), "make", "fuzz")
			cmd.Dir = root
			cmd.Env = append(
				os.Environ(),
				"PATH="+root+string(os.PathListSeparator)+os.Getenv("PATH"),
				"REAL_GO="+realGo,
				"FAIL="+strconv.FormatBool(fail),
			)

			// Act.
			out, err := cmd.CombinedOutput()

			// Assert.
			if (err != nil) != fail {
				t.Fatalf("campaign: %v %s", err, out)
			}
			calls := string(read(t, filepath.Join(root, "calls")))
			count := 2
			if fail {
				count = 1
			}
			if strings.Count(calls, "-fuzz=") != count || !strings.Contains(calls, "-fuzz=^FuzzOne$") ||
				strings.Contains(calls, "-fuzz=^FuzzТекст$") == fail || strings.Count(calls, "-fuzztime=30s") != count {
				t.Fatal(calls)
			}
		})
	}
}

func TestMakeOfflineChecks(t *testing.T) {
	// Arrange.
	cmd := exec.CommandContext(t.Context(), "python3", "scripts/test_checks.py", "-v")
	cmd.Dir = repoRoot(t)
	isolateProcess(cmd)

	// Act.
	output, err := cmd.CombinedOutput()

	// Assert.
	t.Log(string(output))
	if err != nil {
		t.Fatal(err)
	}
}

func TestMakeTaggedProfilesExcludeOrdinaryTests(t *testing.T) {
	// Arrange: an ordinary test fails if either tagged profile executes it.
	root := makeFixture(t)
	write(
		t,
		filepath.Join(root, "ordinary_test.go"),
		[]byte(
			"package fixture\nimport \"testing\"\nfunc TestOrdinary(t *testing.T) { t.Fatal(\"ordinary test executed\") }\n",
		),
	)
	for _, profile := range []struct{ tag, prefix string }{{"integration", "TestIntegration"}, {"e2e", "TestE2E"}} {
		code := "//go:build " + profile.tag + "\n\npackage fixture\nimport (\"os\"; \"testing\")\nfunc " + profile.prefix + "Marker(t *testing.T) { if err := os.WriteFile(os.Getenv(\"MARKER\"), []byte(\"executed\"),0600); err != nil { t.Fatal(err) } }\n"
		write(t, filepath.Join(root, profile.tag+"_test.go"), []byte(code))
		marker := filepath.Join(root, profile.tag+".marker")
		// Act.
		command(t, root, []string{"MARKER=" + marker}, "make", "test-"+profile.tag)
		// Assert: tagged tests actually executed, without the ordinary failing test.
		if string(read(t, marker)) != "executed" {
			t.Fatal("tagged test did not execute")
		}
	}
}

func TestMakePublicationUsesAllModules(t *testing.T) {
	// Arrange: every discovered module belongs to the same inventory.
	root := makeFixture(t)
	for _, dir := range []string{"packages/new", "examples/demo", "tooling", "vendor/ignored", ".cache/ignored"} {
		write(t, filepath.Join(root, dir, "go.mod"), []byte("module example.invalid/fixture\n"))
	}
	// Act.
	actual := command(t, root, nil, "make", "--no-print-directory", "-s", "modules")
	// Assert: a new library module requires no manually maintained list.
	if actual != ".\nexamples/demo\npackages/new\ntooling" {
		t.Fatalf("publication modules: %q", actual)
	}
}

func TestMakeStopsOnAnEarlierModuleFailure(t *testing.T) {
	for _, target := range []string{"test", "test-integration", "test-e2e", "lint", "bench", "cover", "fix", "test-live", "fuzz"} {
		t.Run(target, func(t *testing.T) {
			// Arrange: the first module fails, but a later module would succeed.
			root := makeFixture(t)
			write(t, filepath.Join(root, "packages/last/go.mod"), []byte("module example.invalid/last\n"))
			cmd := exec.CommandContext(t.Context(), "make", target)
			cmd.Dir = root
			cmd.Env = makeToolPath(
				t,
				root,
				"#!/bin/sh\nif [ \"$1\" = config ]; then exit 0; fi\ncase \"$PWD\" in */last) exit 0;; *) exit 1;; esac\n",
			)
			// Act.
			out, err := cmd.CombinedOutput()
			// Assert: successful later modules cannot hide an earlier failure.
			if err == nil {
				t.Fatalf("earlier module failure swallowed: %s", out)
			}
		})
	}
}

func makeToolPath(t *testing.T, root, script string) []string {
	t.Helper()
	bin := filepath.Join(root, "bin")
	for _, name := range []string{"go", "golangci-lint"} {
		path := filepath.Join(bin, name)
		write(t, path, []byte(script))
		if err := os.Chmod(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	return append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}
