"""Run repository tests against independently resolved public module graphs."""
import itertools
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]
SOURCE = ROOT / "integration/downstream"
PREFIX = "github.com/skosovsky/"
GUARD = PREFIX + "guardy"
PROMPTY = PREFIX + "prompty"
TOOLSY = PREFIX + "toolsy"
PLAN = json.loads((SOURCE / "conformance.json").read_text())
FLOOR = PLAN["published"]
PUBLISHED = os.environ.get("GUARDY_PUBLISHED", "v0.16.1")


def go(directory, *args, capture=False):
    result = subprocess.run(
        ["go", *args], cwd=directory, check=False, text=True,
        stdout=subprocess.PIPE if capture else None,
        env=dict(os.environ, GOWORK="off", GOFLAGS="", GOTOOLCHAIN="local"),
    )
    if capture and result.returncode:
        print(result.stdout, flush=True)
    result.check_returncode()
    return result.stdout


def verify(directory, prompt, tool):
    expected = {GUARD + suffix: PUBLISHED
                for suffix in ("", "/integration/downstream", "/ext/jsonschema")}
    expected.update({PROMPTY: prompt, TOOLSY: tool})
    for test in SOURCE.glob("*_test.go"):
        shutil.copy(test, directory)
    go(directory, "mod", "init", "example.org/consumer")
    go(directory, "mod", "edit", *(f"-require={m}@{v}" for m, v in expected.items()))
    go(directory, "mod", "tidy")
    graph = go(directory, "list", "-m", "all", capture=True)
    if "=>" in graph:
        raise SystemExit("unexpected replacement")
    selected = dict(line.split() for line in graph.splitlines()[1:])
    actual = {m: selected.get(m) for m in expected}
    print("requested", expected, "selected", actual, flush=True)
    if actual != expected:
        raise SystemExit("MVS changed the requested graph")
    for tag, prefix in (("integration", "TestIntegration"), ("e2e", "TestE2E")):
        required = {name for test in directory.glob("*_test.go")
                    for name in re.findall(r"^func (" + prefix + r"\w*)\(", test.read_text(), re.M)}
        output = go(directory, "test", "-mod=readonly", "-race", "-count=1", "-v",
                    "-tags=" + tag, "-run", "^" + prefix, ".", capture=True)
        print(output, flush=True)
        passed = set(re.findall(r"^--- PASS: (\w+) ", output, re.M))
        if not required or required != passed or "--- SKIP:" in output:
            raise SystemExit(f"{tag}: skipped or unexpected test set {required ^ passed}")


if __name__ == "__main__":
    core = go(ROOT, "list", "-m", "all", capture=True)
    if any(line.startswith((PROMPTY + " ", TOOLSY + " ")) for line in core.splitlines()):
        raise SystemExit("downstream dependency in core")
    for pair in itertools.product((FLOOR[PROMPTY], "v0.18.4"), (FLOOR[TOOLSY], "v0.22.4")):
        with tempfile.TemporaryDirectory() as tmp:
            verify(Path(tmp), *pair)
