package tooling_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/mod/modfile"
)

func TestRepositoryModulePaths(t *testing.T) {
	// Arrange: use the same discovery as Make and release, without a directory registry.
	root := repoRoot(t)
	modules := strings.Fields(command(t, root, nil, "make", "--no-print-directory", "-s", "modules"))
	workspace, err := modfile.ParseWork("go.work", read(t, filepath.Join(root, "go.work")), nil)
	if err != nil {
		t.Fatal(err)
	}
	if workspace.Go == nil || workspace.Go.Version != "1.27.5" {
		t.Fatal("workspace must use Go 1.27.5")
	}
	if !matchesWorkspace(modules, workspace) {
		t.Fatal("make modules and go.work disagree")
	}
	if len(modules) == 0 || modules[0] != "." {
		t.Fatal("missing root module")
	}
	// Act / Assert.
	for _, dir := range modules {
		path := filepath.Join(root, dir, "go.mod")
		manifest, err := modfile.Parse(path, read(t, path), nil)
		if err != nil {
			t.Fatal(err)
		}
		if manifest.Go == nil || manifest.Go.Version != workspace.Go.Version {
			t.Fatalf("%s minimum Go differs from workspace", dir)
		}
		expected := "github.com/skosovsky/guardy"
		if dir != "." {
			expected += "/" + dir
		}
		if manifest.Module.Mod.Path != expected {
			t.Fatalf("%s: %s != %s", dir, manifest.Module.Mod.Path, expected)
		}
	}
}

func matchesWorkspace(modules []string, workspace *modfile.WorkFile) bool {
	dirs := make([]string, 0, len(workspace.Use))
	for _, use := range workspace.Use {
		dirs = append(dirs, filepath.Clean(use.Path))
	}
	slices.Sort(dirs)
	return slices.Equal(dirs, modules)
}

func TestMissingModuleRejected(t *testing.T) {
	t.Parallel()
	// Arrange.
	workspace, err := modfile.ParseWork("go.work", []byte("go 1.27.5\nuse (\n.\n./new\n)\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	// Act.
	missing := matchesWorkspace([]string{"."}, workspace)
	complete := matchesWorkspace([]string{".", "new"}, workspace)
	extra := matchesWorkspace([]string{".", "new", "unregistered"}, workspace)
	// Assert.
	if missing || extra || !complete {
		t.Fatal("module inventory mismatch was not detected")
	}
}
