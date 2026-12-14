"""Check that example workflows pin the action SHAs .github/workflows pins.

Dependabot updates .github/workflows only. Every `uses` value in
examples/ci/**/*.yml and *.yaml must be a plain scalar that equals an
`owner/repo[/path]@<40-hex SHA>` pinned in .github/workflows/*.yml.

A file counts as a GitHub workflow when it has a top-level `on` or `jobs`
key, or a `uses` key anywhere. Such a file must have a non-empty `jobs`
mapping whose jobs have a `steps` list or a job-level `uses`. At least one
example workflow must exist, so the check never passes on nothing.

    python3 -I hack/check-actions.py ROOT

Exit status: 0 every pin matches, 1 a mismatch or a malformed workflow, 2 a
file that doesn't parse or a missing directory.
"""
import glob
import os
import re
import sys

import yaml

PIN = re.compile(r"[A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+@[0-9a-f]{40}")


def uses_nodes(node, seen=None):
    """Yield the value node of every `uses` key under node."""
    seen = set() if seen is None else seen
    if id(node) in seen:
        return
    seen.add(id(node))
    if isinstance(node, yaml.MappingNode):
        for key, value in node.value:
            if isinstance(key, yaml.ScalarNode) and key.value == "uses":
                yield value
            yield from uses_nodes(key, seen)
            yield from uses_nodes(value, seen)
    elif isinstance(node, yaml.SequenceNode):
        for item in node.value:
            yield from uses_nodes(item, seen)


def compose(path):
    with open(path, encoding="utf-8") as f:
        return [n for n in yaml.compose_all(f, Loader=yaml.SafeLoader) if n is not None]


def plain(node):
    """The value of a plain scalar node, or None for anything else."""
    if isinstance(node, yaml.ScalarNode) and node.style is None:
        return node.value
    return None


def is_workflow(doc, nodes):
    if isinstance(doc, dict) and ("jobs" in doc or "on" in doc or True in doc):
        return True
    return any(True for n in nodes for _ in uses_nodes(n))


def jobs_problem(doc):
    jobs = doc.get("jobs") if isinstance(doc, dict) else None
    if not isinstance(jobs, dict) or not jobs:
        return "has no jobs mapping"
    for name, job in jobs.items():
        if not isinstance(job, dict):
            return f"job {name} is not a mapping"
        if not isinstance(job.get("steps"), list) and "uses" not in job:
            return f"job {name} has no steps list and no uses"
    return None


def main(root):
    workflows = sorted(glob.glob(os.path.join(root, ".github/workflows/*.yml")))
    if not workflows:
        print(f"no files in {root}/.github/workflows", file=sys.stderr)
        return 2
    pinned = set()
    for path in workflows:
        for doc in compose(path):
            for value in uses_nodes(doc):
                ref = plain(value)
                if ref is not None and PIN.fullmatch(ref):
                    pinned.add(ref)

    examples = os.path.join(root, "examples/ci")
    files = sorted(
        glob.glob(os.path.join(examples, "**/*.yml"), recursive=True)
        + glob.glob(os.path.join(examples, "**/*.yaml"), recursive=True)
    )
    problems, found = [], 0
    for path in files:
        rel = os.path.relpath(path, root)
        with open(path, encoding="utf-8") as f:
            docs = list(yaml.safe_load_all(f))
        nodes = compose(path)
        if not any(is_workflow(d, nodes) for d in docs):
            continue
        found += 1
        for doc in docs:
            problem = jobs_problem(doc)
            if problem:
                problems.append(f"{rel} {problem}")
        for node in nodes:
            for value in uses_nodes(node):
                ref = plain(value)
                if ref is None:
                    problems.append(f"{rel}:{value.start_mark.line + 1}: uses is not a plain scalar")
                elif ref not in pinned:
                    same = sorted(p for p in pinned if p.split("@")[0] == ref.split("@")[0])
                    want = ", ".join(same) if same else "nothing for it"
                    problems.append(f"{rel}:{value.start_mark.line + 1}: uses {ref}; .github/workflows pins {want}")
    if not found:
        problems.append(f"no GitHub workflow under {os.path.relpath(examples, root)}")
    for p in problems:
        print(p, file=sys.stderr)
    return 1 if problems else 0


if __name__ == "__main__":
    if len(sys.argv) != 2:
        print("usage: check-actions.py ROOT", file=sys.stderr)
        sys.exit(2)
    try:
        sys.exit(main(sys.argv[1]))
    except (OSError, yaml.YAMLError) as e:
        print(f"check-actions: {e}", file=sys.stderr)
        sys.exit(2)
