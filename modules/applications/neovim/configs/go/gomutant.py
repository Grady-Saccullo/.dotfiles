"""usage: gomutant FILE OLD NEW [go test arguments]

Does a test fail when OLD in FILE becomes NEW? OLD must occur exactly once.
The arguments default to the package FILE is in. The working tree is never
written: the change reaches the compiler through `go test -overlay`.

exit 0  caught: a test failed
exit 1  survived: every test passed, so none covers the change
exit 2  no verdict: the change did not apply or build, or no test ran
"""

import json
import os
import pathlib
import subprocess
import sys
import tempfile


def main(argv):
    if len(argv) < 3:
        print(__doc__, file=sys.stderr)
        return 2
    path, old, new = pathlib.Path(argv[0]).resolve(), argv[1], argv[2]
    package = "./" + os.path.relpath(path.parent)
    source = path.read_text()
    if source.count(old) != 1:
        print(f"no verdict: OLD occurs {source.count(old)} times in {argv[0]}")
        return 2
    # Go ignores an overlay for any other spelling of the path, such as one with a symlink resolved.
    listed = subprocess.run(
        ["go", "list", "-e", "-f", "{{.Dir}}", package],
        stdout=subprocess.PIPE,
        text=True,
    )
    if not listed.stdout.strip():
        print(f"no verdict: go finds no package in {path.parent}")
        return 2
    target = os.path.join(listed.stdout.strip(), path.name)
    # A new directory each run: go caches a build by the overlay's path and size.
    with tempfile.TemporaryDirectory(prefix="gomutant-") as tmp:
        mutant, overlay = (
            pathlib.Path(tmp, path.name),
            pathlib.Path(tmp, "overlay.json"),
        )
        mutant.write_text(source.replace(old, new))
        overlay.write_text(json.dumps({"Replace": {target: str(mutant)}}))
        run = subprocess.run(
            ["go", "test", "-count=1", f"-overlay={overlay}", *(argv[3:] or [package])],
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
        )
    lines = run.stdout.splitlines()
    print("\n".join(lines[-25:]))
    # go test also exits 1 for a build error or a bad flag, so a verdict needs a test's own line.
    if any("[build failed]" in x or "[setup failed]" in x for x in lines):
        print("no verdict: the change did not build")
        return 2
    if run.returncode and any(
        x.lstrip().startswith(("--- FAIL", "panic: ", "fatal error: ")) for x in lines
    ):
        print("caught: a test failed")
        return 0
    if run.returncode == 0 and any(
        x.startswith("ok") and "[no tests to run]" not in x for x in lines
    ):
        print("survived: every test passed")
        return 1
    print("no verdict: no test ran")
    return 2


sys.exit(main(sys.argv[1:]))
