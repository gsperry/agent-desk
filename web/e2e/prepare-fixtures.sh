#!/bin/sh
# Copies the fixtures for a test run and builds a small git repository the
# Changes view can read.
set -eu
rm -rf .e2e-fixtures
cp -RL ../testdata/fixtures/desk .e2e-fixtures
repo=.e2e-fixtures/repo
mkdir -p "$repo"
g() { git -C "$repo" -c user.name=fixture -c user.email=fixture@example.com -c init.defaultBranch=main -c commit.gpgsign=false -c core.hooksPath=/dev/null "$@"; }
g init -q
printf 'one\ntwo\nthree\n' > "$repo/notes.md"
# A Markdown file for the file viewer, linking back to the notes,
# committed so the Changes view still shows only notes.md.
mkdir -p "$repo/docs"
cat > "$repo/docs/guide.md" <<'MD'
# Review guide

Read the [notes](../notes.md) first, then the [checklist](#checklist).
A second line in the same paragraph.

## Steps

| Step | Who |
| --- | --- |
| Read | reviewer |
| Reply | author |

```go
func main() {}
```

## Checklist

- [x] Tests pass
- [ ] Docs updated

![diagram](diagram.png)
MD
g add notes.md docs/guide.md
g commit -q -m base
printf 'one\nTWO\nthree\nfour\n' > "$repo/notes.md"
