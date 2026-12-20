//go:build integration

package tooling_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/mod/semver"
	"golang.org/x/mod/sumdb/dirhash"
)

const guardRoot = "github.com/skosovsky/guardy"

func releaseVersion(t *testing.T, root string) string {
	t.Helper()
	version := peerPlan(t, root).Release
	if !semver.IsValid(version) || semver.Canonical(version) != version || semver.Prerelease(version) != "" {
		t.Fatal("invalid planned release version")
	}
	title, _, _ := strings.Cut(string(read(t, filepath.Join(root, "docs/releases", version, "NOTICE.md"))), "\n")
	if (title != "# Guardy v0.14.3 → "+version && title != "# guardy "+version && title != "# "+version) ||
		semver.Compare(version, "v0.14.3") <= 0 {
		t.Fatal("invalid release plan", title)
	}
	return version
}

type archiveSums struct{ Sum, GoModSum string }

func proxySums(t *testing.T, proxy, version string, paths []string) map[string]archiveSums {
	t.Helper()
	sums := make(map[string]archiveSums)
	for _, path := range paths {
		base := filepath.Join(proxy, path, "@v", version)
		zip, err := dirhash.HashZip(base+".zip", dirhash.Hash1)
		if err != nil {
			t.Fatal(err)
		}
		mod, err := dirhash.Hash1(
			[]string{"go.mod"},
			func(string) (io.ReadCloser, error) { return os.Open(base + ".mod") },
		)
		if err != nil {
			t.Fatal(err)
		}
		sums[path] = archiveSums{zip, mod}
	}
	return sums
}

func includePeerSums(t *testing.T, root string, peers map[string]string, sums map[string]archiveSums) {
	t.Helper()
	data := read(t, filepath.Join(root, "integration/downstream/go.sum"))
	for name, version := range peers {
		var pair archiveSums
		for line := range strings.Lines(string(data)) {
			fields := strings.Fields(line)
			if len(fields) != 3 || fields[0] != name {
				continue
			}
			switch fields[1] {
			case version:
				pair.Sum = fields[2]
			case version + "/go.mod":
				pair.GoModSum = fields[2]
			}
		}
		if pair.Sum == "" || pair.GoModSum == "" {
			t.Fatal("missing peer sums", name)
		}
		sums[name] = pair
	}
}

func verifyGraph(graph string, expected map[string]string, sums map[string]archiveSums) error {
	dec := json.NewDecoder(strings.NewReader(graph))
	seen := map[string]bool{}
	for dec.More() {
		var m struct {
			Path     string `json:"Path"`
			Version  string `json:"Version"`
			Replace  any    `json:"Replace"`
			Sum      string `json:"Sum"`
			GoModSum string `json:"GoModSum"`
		}
		if err := dec.Decode(&m); err != nil {
			return err
		}
		if m.Replace != nil {
			return fmt.Errorf("replacement for %s", m.Path)
		}
		version, required := expected[m.Path]
		if required && version != m.Version || !required && isOwnModule(m.Path) {
			return fmt.Errorf("unexpected selection %s@%s", m.Path, m.Version)
		}
		if want, ok := sums[m.Path]; ok &&
			(want.Sum != m.Sum || want.GoModSum != m.GoModSum || want.Sum == "" || want.GoModSum == "") {
			return fmt.Errorf("different checksum %s", m.Path)
		}
		seen[m.Path] = true
	}
	for name := range expected {
		if !seen[name] {
			return fmt.Errorf("missing %s", name)
		}
	}
	return nil
}

func validatePeers(p peerSelection) error {
	pins := map[string][2]string{
		"toolsy":  {"8fa73285c2bdef0b1171a54c297b114ef3228657", "v0.20.9"},
		"prompty": {"7183d5828fc06e926fc0614a115db1364cb5aa8b", "v0.17.3"},
	}
	if len(p.Sources) != len(pins) || len(p.Published) != len(pins) {
		return errors.New("wrong peer set")
	}
	for name, pin := range pins {
		source := p.Sources[name]
		path := "github.com/skosovsky/" + name
		if source.Repository != "https://"+path+".git" || source.Revision != pin[0] || p.Published[path] != pin[1] {
			return fmt.Errorf("wrong peer %s", name)
		}
	}
	return nil
}

func peerPlan(t *testing.T, root string) peerSelection {
	t.Helper()
	var p peerSelection
	data := read(t, filepath.Join(root, "integration/downstream/conformance.json"))
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		t.Fatal(err)
	}
	if !json.Valid(data) {
		t.Fatal("invalid conformance document")
	}
	if err := validatePeers(p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestIntegrationGraphControls(t *testing.T) {
	// Arrange.
	root := repoRoot(t)
	p := peerPlan(t, root)
	missing := peerPlan(t, root)
	delete(missing.Published, "github.com/skosovsky/toolsy")
	source := p.Sources["prompty"]
	source.Revision = strings.Repeat("0", 40)
	p.Sources["prompty"] = source
	const valid = `{"Path":"peer","Version":"v1.0.0","Sum":"zip","GoModSum":"mod"}`
	expected := map[string]string{"peer": "v1.0.0"}
	sums := map[string]archiveSums{"peer": {"zip", "mod"}}

	// Act and assert each independent control.
	if validatePeers(missing) == nil || validatePeers(p) == nil || verifyGraph(valid, expected, sums) != nil {
		t.Fatal("peer controls")
	}
	for _, bad := range []string{"", valid + `{"Path":"extra","Replace":{}}`, strings.ReplaceAll(valid, "zip", "other"), strings.ReplaceAll(valid, `"mod"`, `"other"`)} {
		if verifyGraph(bad, expected, sums) == nil {
			t.Fatal("accepted invalid graph")
		}
	}
}

func TestIntegrationMVSControl(t *testing.T) {
	// Arrange. Local manifests alone are sufficient to reproduce selection.
	dir := t.TempDir()
	proxy := filepath.Join(dir, "proxy")
	env := []string{
		"GOENV=off",
		"GOFLAGS=-modcacherw",
		"GONOPROXY=none",
		"GOPRIVATE=",
		"GOSUMDB=off",
		"GOMODCACHE=" + filepath.Join(dir, "cache"),
		"GOPROXY=file://" + proxy,
	}
	target := releaseVersion(t, repoRoot(t))
	const dependent = guardRoot + "/integration/downstream"
	const low = "v0.0.999"
	write(
		t,
		filepath.Join(dir, "go.mod"),
		fmt.Appendf(
			nil,
			"module example.invalid/consumer\ngo 1.27.5\nrequire %s v0.14.3\nrequire %s %s\n",
			guardRoot,
			dependent,
			target,
		),
	)
	for _, m := range []struct{ path, version, edge string }{{guardRoot, "v0.14.3", ""}, {guardRoot, low, ""}, {dependent, target, "require " + guardRoot + " " + low}} {
		base := filepath.Join(proxy, m.path, "@v", m.version)
		write(t, base+".mod", fmt.Appendf(nil, "module %s\ngo 1.27.5\n%s\n", m.path, m.edge))
		write(t, base+".info", fmt.Appendf(nil, `{"Version":%q,"Time":"2026-01-01T00:00:00Z"}`, m.version))
	}

	// Act.
	graph := command(t, dir, env, "go", "list", "-mod=mod", "-m", "-json", "all")
	expected := map[string]string{guardRoot: low, dependent: target}
	rejected := verifyGraph(graph, expected, nil)

	// Assert.
	expected[guardRoot] = "v0.14.3"
	if rejected == nil || verifyGraph(graph, expected, nil) != nil {
		t.Fatal("MVS control failed", graph)
	}
	t.Log(rejected)
}
