package tooling_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (f releaseFixture) record(name string) string {
	return filepath.Join(f.repo, ".git/library-releases/active", name)
}

func (f releaseFixture) commit(t *testing.T) string {
	t.Helper()
	command(t, f.repo, nil, "git", "add", ".")
	command(t, f.repo, nil, "git", "commit", "--no-gpg-sign", "-qm", "fixture changes")
	return command(t, f.repo, nil, "git", "rev-parse", "HEAD")
}

func (f releaseFixture) refs(t *testing.T) string {
	t.Helper()
	return command(t, f.repo, nil, "git", "ls-remote", "--refs", f.remote)
}

func TestBreakUnsigned(t *testing.T) {
	t.Parallel()
	// Arrange. Enable signing at the repository level and make a key lookup observable.
	f := newReleaseFixture(t)
	command(t, f.remote, nil, "git", "update-ref", "refs/tags/v0.14.3", "main")
	write(t, filepath.Join(f.repo, "docs/releases/v0.15.0/NOTICE.md"), []byte("# Guardy v0.14.3 → v0.15.0\n"))
	f.source = f.commit(t)
	before := f.refs(t)
	marker := filepath.Join(t.TempDir(), "called")
	program := marker + ".sh"
	write(t, program, []byte("#!/bin/sh\ntouch \""+marker+"\"\nexit 1\n"))
	if err := os.Chmod(program, 0700); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{"commit.gpgSign": "true", "tag.gpgSign": "true", "push.gpgSign": "true", "user.signingkey": "fixture", "gpg.program": program} {
		command(t, f.repo, nil, "git", "config", key, value)
	}

	// Act. Decline, then resume the verified candidate.
	out, err := f.answer(t, "n", "break", f.source)
	if err == nil || !strings.Contains(out, "aborted") || f.refs(t) != before {
		t.Fatal(out)
	}
	candidate := strings.TrimSpace(string(read(t, f.record("candidate"))))
	live := string(read(t, f.record("gate-test-live.log")))
	out, err = f.invoke(t, "resume")

	// Assert.
	if err != nil || candidate == f.source || string(read(t, f.record("gate-test-live.log"))) != live {
		t.Fatal(out)
	}
	for _, ref := range []string{"refs/tags/v0.15.0", "refs/tags/packages/test/v0.15.0"} {
		if command(t, f.remote, nil, "git", "rev-parse", ref) != candidate {
			t.Fatal(ref)
		}
	}
	if strings.Contains(command(t, f.remote, nil, "git", "cat-file", "-p", candidate), "\ngpgsig ") {
		t.Fatal("signed commit")
	}
	if _, err = os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("signing program invoked")
	}
	if strings.Contains(command(t, f.record("checkout"), nil, "git", "config", "--local", "--list"), "gpg") {
		t.Fatal("signing configuration copied")
	}
}

func TestBreakPreflight(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"notice", "insteadOf", "pushInsteadOf", "manifest"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			// Arrange.
			f := newReleaseFixture(t)
			switch mode {
			case "insteadOf", "pushInsteadOf":
				command(t, f.repo, nil, "git", "config", "url.ssh://fixture.invalid/."+mode, f.remote)
			case "manifest":
				write(t, filepath.Join(f.repo, "packages/test/go.mod"), []byte("module example.invalid/wrong\n"))
				f.source = f.commit(t)
			}
			op := "patch"
			if mode == "notice" {
				op = "break"
			}

			// Act.
			out, err := f.invoke(t, op, f.source)

			// Assert. Inspect the bare repository directly, outside the rewritten caller.
			if err == nil {
				t.Fatal(out)
			}
			if _, err = os.Stat(f.record("")); !os.IsNotExist(err) {
				t.Fatal("active created")
			}
			if command(t, f.remote, nil, "git", "ls-remote", "--refs", f.remote) != f.initialRefs {
				t.Fatal("remote changed")
			}
		})
	}
}

func TestReleaseUnsentRecovery(t *testing.T) {
	t.Parallel()
	// Arrange. Only the rewritten graph fails.
	f := newReleaseFixture(t)
	file := filepath.Join(f.repo, "Makefile")
	original := read(t, file)
	write(t, file, append(original, []byte("bench:\n\t@grep -q replace packages/test/go.mod\n")...))
	f.source = f.commit(t)

	// Act. A failed final target must block both initial publication and resume.
	for _, op := range []string{"patch", "resume"} {
		if out, err := f.invoke(t, op); err == nil || f.refs(t) != f.initialRefs {
			t.Fatal(out)
		}
	}
	if !strings.Contains(string(read(t, f.record("gate-bench.log"))), "exit 2") {
		t.Fatal("bench failure missing")
	}
	if out, err := f.invoke(t, "abandon"); err != nil {
		t.Fatal(out)
	}
	write(t, file, original)
	fixed := f.commit(t)
	out, err := f.invoke(t, "patch", fixed)

	// Assert.
	if err != nil || !strings.Contains(f.refs(t), fixed) {
		t.Fatal(out)
	}
}

func TestBreakStaleVersion(t *testing.T) {
	t.Parallel()
	// Arrange.
	f := newReleaseFixture(t)
	if out, err := f.answer(t, "n", "patch"); err == nil || !strings.Contains(out, "aborted") {
		t.Fatal(out)
	}
	command(t, f.remote, nil, "git", "update-ref", "refs/tags/v0.14.3", "main")
	before := f.refs(t)

	// Act.
	out, err := f.invoke(t, "resume")

	// Assert.
	if err == nil || !strings.Contains(out, "version changed") || f.refs(t) != before {
		t.Fatal(out)
	}
}

func TestReleaseRejectsBrokenCandidateGraph(t *testing.T) {
	t.Parallel()
	// Arrange. The source fixture has a valid replacement but a nonexistent package.
	f := newReleaseFixture(t)
	write(
		t,
		filepath.Join(f.repo, "packages/test/adapter.go"),
		[]byte("package adapter\nimport _ \"example.invalid/fixture/missing\"\n"),
	)
	f.source = f.commit(t)

	// Act. The external graph must fail before the prompt.
	out, err := f.invoke(t, "patch", f.source)

	// Assert.
	if err == nil || !strings.Contains(out, "fixture/missing") || strings.Contains(out, "Destination:") ||
		f.refs(t) != f.initialRefs {
		t.Fatal(out)
	}
	if _, err = os.Stat(f.record("verified")); !os.IsNotExist(err) {
		t.Fatal("broken graph verified")
	}
}

func TestMakeReleaseEntry(t *testing.T) {
	t.Parallel()
	// Arrange.
	root := makeFixture(t)
	sha := strings.Repeat("a", 40)
	script := filepath.Join(root, "scripts/release.sh")
	write(t, script, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" >> calls\n"))
	if err := os.Chmod(script, 0700); err != nil {
		t.Fatal(err)
	}

	// Act.
	command(t, root, nil, "make", "release", "RELEASE_SOURCE="+sha)
	defaultTarget := command(t, root, nil, "make", "-n")

	// Assert.
	if string(read(t, filepath.Join(root, "calls"))) != "break\n"+sha+"\n" ||
		strings.Contains(defaultTarget, "release.sh") {
		t.Fatal(defaultTarget)
	}
}

func TestReleaseRejectsLateLocalTag(t *testing.T) {
	t.Parallel()
	// Arrange.
	f := newReleaseFixture(t)
	if out, err := f.answer(t, "n", "patch"); err == nil || !strings.Contains(out, "aborted") {
		t.Fatal(out)
	}
	command(t, f.repo, nil, "git", "update-ref", "refs/tags/packages/test/v0.0.1", "HEAD^")

	// Act.
	out, err := f.invoke(t, "resume")

	// Assert.
	if err == nil || !strings.Contains(out, "local tag collision") || f.refs(t) != f.initialRefs {
		t.Fatal(out)
	}
}

func TestReleaseRequiresDeliveredReceipt(t *testing.T) {
	t.Parallel()
	// Arrange.
	f := newReleaseFixture(t)
	if out, err := f.invoke(t, "patch"); err != nil {
		t.Fatal(out)
	}
	before := f.refs(t)
	if err := os.Rename(f.record("verified"), f.record("lost")); err != nil {
		t.Fatal(err)
	}

	// Act and assert. Remote delivery alone cannot certify verification.
	for _, op := range []string{"resume", "finish"} {
		if out, err := f.invoke(
			t,
			op,
		); err == nil || f.refs(t) != before ||
			strings.Contains(out, "Published and verified") {
			t.Fatal(op, out)
		}
	}
}

func TestReleaseUnknownDependency(t *testing.T) {
	t.Parallel()
	// Arrange.
	f := newReleaseFixture(t)
	file := filepath.Join(f.repo, "go.mod")
	write(t, file, append(read(t, file), []byte("\nrequire example.invalid/fixture/missing v0.0.1\n")...))
	f.source = f.commit(t)

	// Act.
	out, err := f.invoke(t, "patch", f.source)

	// Assert.
	if err == nil || !strings.Contains(out, "fixture/missing") || f.refs(t) != f.initialRefs {
		t.Fatal(out)
	}
	if _, err = os.Stat(f.record("")); !os.IsNotExist(err) {
		t.Fatal("unknown dependency passed preflight")
	}
}

func TestReleaseMissingStatus(t *testing.T) {
	t.Parallel()
	// Arrange.
	f := newReleaseFixture(t)
	if out, err := f.answer(t, "n", "patch"); err == nil || !strings.Contains(out, "aborted") {
		t.Fatal(out)
	}
	if err := os.Rename(f.record("status"), f.record("lost")); err != nil {
		t.Fatal(err)
	}

	// Act.
	out, err := f.answer(t, "n", "resume")

	// Assert.
	if err == nil || strings.Contains(out, "Destination:") || f.refs(t) != f.initialRefs {
		t.Fatal(out)
	}
}

func TestReleaseRefPathCollision(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, ref string
		late      bool
	}{
		{"parent", "refs/tags/packages/test", false},
		{"child", "refs/tags/v0.0.1/reserved", false},
		{"late", "refs/tags/packages/test", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// Arrange.
			f := newReleaseFixture(t)
			op := "patch"
			if tc.late {
				if out, err := f.answer(t, "n", "patch"); err == nil || !strings.Contains(out, "aborted") {
					t.Fatal(out)
				}
				op = "resume"
			}
			command(t, f.remote, nil, "git", "update-ref", tc.ref, "main")
			before := f.refs(t)

			// Act.
			out, err := f.answer(t, "n", op)

			// Assert.
			if err == nil || !strings.Contains(out, "remote tag collision") || strings.Contains(out, "Destination:") ||
				f.refs(t) != before {
				t.Fatal(out)
			}
			if !tc.late {
				if _, err = os.Stat(f.record("")); !os.IsNotExist(err) {
					t.Fatal("preflight created active")
				}
			}
		})
	}
}

func TestReleaseDirtyInspection(t *testing.T) {
	t.Parallel()
	// Arrange. A failed fuzz run leaves a reproduction in the sealed checkout.
	f := newReleaseFixture(t)
	command(t, f.remote, nil, "git", "update-ref", "refs/tags/v0.14.3", "main")
	before := f.refs(t)
	file := filepath.Join(f.repo, "Makefile")
	original := read(t, file)
	write(t, file, append(original, []byte("fuzz:\n\t@echo sample > corpus.tmp && false\n")...))
	source := f.commit(t)
	if out, err := f.invoke(t, "patch", source); err == nil || strings.Contains(out, "Destination:") {
		t.Fatal(out)
	}
	t.Logf("initial refs %s, phase %s", before, read(t, f.record("phase")))
	if !strings.Contains(string(read(t, f.record("gate-fuzz.log"))), "exit 2") {
		t.Fatal("expected fuzz failure")
	}

	// Act. Neither inspection nor a rejected resume may prevent safe archival.
	for _, op := range []string{"inspect", "inspect", "resume"} {
		out, err := f.invoke(t, op)
		t.Logf("%s: %s status %s", op, out, read(t, f.record("status")))
		if err == nil || !strings.Contains(out, "candidate is dirty") || f.refs(t) != before {
			t.Error(op, out)
		}
	}
	if string(read(t, f.record("attempted"))) != "no\n" || string(read(t, f.record("status"))) != "none\n" {
		t.Fatal("unexpected attempt")
	}
	if out, err := f.invoke(t, "abandon"); err != nil {
		t.Fatal(out)
	}

	// Assert. Preserve evidence and restart without sending the corrected source.
	history := filepath.Join(filepath.Dir(f.record("")), "history/abandoned.*/transaction")
	archives, err := filepath.Glob(history)
	if err != nil || len(archives) != 1 || f.refs(t) != before {
		t.Fatal(archives, err)
	}
	if string(read(t, filepath.Join(archives[0], "checkout/corpus.tmp"))) != "sample\n" ||
		!strings.Contains(string(read(t, filepath.Join(archives[0], "gate-fuzz.log"))), "exit 2") {
		t.Fatal("lost diagnostic")
	}
	write(t, file, original)
	fixed := f.commit(t)
	out, err := f.answer(t, "n", "patch", fixed)
	if err == nil || !strings.Contains(out, "aborted") || !strings.Contains(out, fixed) || f.refs(t) != before {
		t.Fatal(out)
	}
}

func TestReleaseAbandonEvidence(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"unknown", "missing", "offline", "destination", "main", "tag", "planned"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			// Arrange. Stop in preparation before any delivery is possible.
			f := newReleaseFixture(t)
			write(t, filepath.Join(f.repo, "reject-check"), nil)
			if out, err := f.invoke(t, "patch", f.commit(t)); err == nil {
				t.Fatal(out)
			}
			if string(read(t, f.record("attempted"))) != "no\n" {
				t.Fatal("expected unsent preparation")
			}
			f.invalidateEvidence(t, mode)

			// Act.
			out, err := f.invoke(t, "abandon")

			// Assert.
			if err == nil || string(read(t, f.record("phase"))) != "preparing\n" {
				t.Fatal(out)
			}
		})
	}
}

func TestReleaseReceiptMismatch(t *testing.T) {
	t.Parallel()
	// Arrange.
	f := newReleaseFixture(t)
	if out, err := f.answer(t, "n", "patch"); err == nil || !strings.Contains(out, "aborted") {
		t.Fatal(out)
	}
	receipt := string(read(t, f.record("verified")))
	for _, field := range []string{"candidate", "modules"} {
		// Act. Change only the recorded proof.
		value := string(read(t, f.record(field)))
		changed := strings.Replace(receipt, value, "other\n", 1)
		write(t, f.record("verified"), []byte(changed))
		out, err := f.invoke(t, "resume")

		// Assert.
		if err == nil || !strings.Contains(out, "verification mismatch") || f.refs(t) != f.initialRefs {
			t.Fatal(field, out)
		}
	}
}

func (f releaseFixture) invalidateEvidence(t *testing.T, mode string) {
	t.Helper()
	switch mode {
	case "unknown":
		write(t, f.record("status"), []byte("unknown\n"))
	case "missing":
		if err := os.Rename(f.record("attempted"), f.record("lost")); err != nil {
			t.Fatal(err)
		}
	case "offline":
		if err := os.Rename(f.remote, f.remote+"-offline"); err != nil {
			t.Fatal(err)
		}
	case "destination":
		command(t, f.repo, nil, "git", "clone", "--bare", f.remote, f.remote+"-copy")
		command(t, f.repo, nil, "git", "remote", "set-url", "origin", f.remote+"-copy")
	case "main":
		command(t, f.remote, nil, "git", "update-ref", "-d", "refs/heads/main")
	case "tag":
		command(t, f.remote, nil, "git", "update-ref", "refs/tags/unrelated", "main")
	case "planned":
		command(t, f.remote, nil, "git", "update-ref", "refs/tags/packages/test/v0.0.1", "main")
	}
}
