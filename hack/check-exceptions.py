"""Check that every scanner exception says why and when it ends.

- .trivyignore.yaml: every entry has a `statement` and an `expired_at`
  date that hasn't passed; a vulnerability entry also has `purls`, so it
  covers one package and not the CVE everywhere.
- .grype.yaml: every entry under `ignore` has a `reason` and a
  `# expires: YYYY-MM-DD` comment that hasn't passed, either at the end of
  the entry's first line or in the comment lines right above it.
- Opengrep: every suppression comment reads
  `nosemgrep: <rule-id> -- <reason>`; `nosem` and `noopengrep` aren't used.
  It reads the files Git tracks, or every file when ROOT isn't a checkout.

A date passes at the end of its day, in UTC.

    python3 -I hack/check-exceptions.py [--today YYYY-MM-DD] ROOT

Exit status: 0 all good, 1 a problem, 2 a file that's missing or doesn't
parse.
"""
import datetime
import os
import re
import subprocess
import sys

import yaml

TRIVY_KINDS = ("vulnerabilities", "misconfigurations", "secrets", "licenses")
EXPIRES = re.compile(r"#\s*expires:\s*(\S+)\s*$")
SUPPRESS = re.compile(r"\b(nosemgrep|nosem|noopengrep)\b")
SUPPRESS_FORM = re.compile(r"nosemgrep: [A-Za-z0-9_.-]+ -- \S")
# This checker and its test spell out the forms they reject.
SELF = {"hack/check-exceptions.py", "test/check-exceptions/run.sh"}


def parse_date(value):
    if isinstance(value, datetime.datetime):
        return value.date()
    if isinstance(value, datetime.date):
        return value
    try:
        return datetime.date.fromisoformat(str(value))
    except ValueError:
        return None


def load(path):
    try:
        with open(path, encoding="utf-8") as f:
            text = f.read()
        return text, yaml.compose(text)
    except (OSError, yaml.YAMLError) as e:
        print(f"{path}: {e}")
        sys.exit(2)


def check_trivy(root, today, problems):
    path = os.path.join(root, ".trivyignore.yaml")
    text, _ = load(path)
    data = yaml.safe_load(text)
    for kind in TRIVY_KINDS:
        for i, entry in enumerate((data or {}).get(kind) or []):
            where = f".trivyignore.yaml: {kind}[{i}] {entry.get('id', '?')}"
            if not str(entry.get("statement") or "").strip():
                problems.append(f"{where}: no statement")
            if kind == "vulnerabilities" and not entry.get("purls"):
                problems.append(f"{where}: no purls, so it covers every package")
            expires = parse_date(entry.get("expired_at"))
            if expires is None:
                problems.append(f"{where}: no expired_at date")
            elif expires < today:
                problems.append(f"{where}: expired on {expires}")


def check_grype(root, today, problems):
    path = os.path.join(root, ".grype.yaml")
    text, node = load(path)
    lines = text.splitlines()
    ignore = None
    if isinstance(node, yaml.MappingNode):
        for key, value in node.value:
            if key.value == "ignore":
                ignore = value
    if ignore is None or not isinstance(ignore, yaml.SequenceNode):
        return
    for i, item in enumerate(ignore.value):
        entry = yaml.safe_load(yaml.serialize(item)) or {}
        where = f".grype.yaml: ignore[{i}] {entry.get('vulnerability', '?')}"
        if not str(entry.get("reason") or "").strip():
            problems.append(f"{where}: no reason")
        # The entry's first line, then the comment lines right above it.
        line = item.start_mark.line
        candidates = [lines[line]]
        above = line - 1
        while above >= 0 and lines[above].lstrip().startswith("#"):
            candidates.append(lines[above])
            above -= 1
        found = [m.group(1) for c in candidates if (m := EXPIRES.search(c))]
        if not found:
            problems.append(f"{where}: no '# expires: YYYY-MM-DD' comment")
            continue
        expires = parse_date(found[0])
        if expires is None:
            problems.append(f"{where}: expiry {found[0]} isn't a date")
        elif expires < today:
            problems.append(f"{where}: expired on {expires}")


def source_files(root):
    if os.path.exists(os.path.join(root, ".git")):
        out = subprocess.run(["git", "-C", root, "ls-files", "-z"], capture_output=True, check=True).stdout
        return [f for f in out.decode().split("\0") if f]
    files = []
    for directory, dirs, names in os.walk(root):
        dirs[:] = [d for d in dirs if d != ".git"]
        files += [os.path.relpath(os.path.join(directory, n), root) for n in names]
    return files


def check_suppressions(root, problems):
    for rel in sorted(source_files(root)):
        if rel in SELF:
            continue
        try:
            with open(os.path.join(root, rel), encoding="utf-8") as f:
                text = f.read()
        except (OSError, UnicodeDecodeError):
            continue  # deleted from the working tree, or binary
        for number, line in enumerate(text.splitlines(), 1):
            for m in SUPPRESS.finditer(line):
                if not SUPPRESS_FORM.match(line, m.start()):
                    problems.append(f"{rel}:{number}: write 'nosemgrep: <rule-id> -- <reason>'")


def main(argv):
    today = datetime.datetime.now(datetime.timezone.utc).date()
    if len(argv) == 4 and argv[1] == "--today":
        today = parse_date(argv[2])
        argv = argv[:1] + argv[3:]
    if len(argv) != 2 or today is None:
        print("usage: check-exceptions.py [--today YYYY-MM-DD] ROOT")
        return 2
    root = argv[1]
    problems = []
    check_trivy(root, today, problems)
    check_grype(root, today, problems)
    check_suppressions(root, problems)
    for p in problems:
        print(p)
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
