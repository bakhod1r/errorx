#!/usr/bin/env bash
# Copies the repository's root Markdown into docs/ as Jekyll pages, so the site
# and the repo never drift. Everything it writes is gitignored (see
# docs/.gitignore); run it locally the same way CI does.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
docs="$repo_root/docs"

# page <source> <output> <title> <nav_order>
page() {
  local src="$1" out="$2" title="$3" order="$4"
  {
    printf -- '---\n'
    printf -- 'title: %s\n' "$title"
    printf -- 'nav_order: %s\n' "$order"
    printf -- '---\n\n'
    # Point links that target files in the repo at GitHub instead of at a page
    # that does not exist on the site.
    sed -E 's#\]\((LICENSE|Makefile|\.golangci\.yml)\)#](https://github.com/bakhod1r/errorx/blob/main/\1)#g' "$src"
  } > "$docs/$out"
}

page "$repo_root/README.md"       index.md        Home         1
page "$repo_root/CONTRIBUTING.md" contributing.md Contributing 2
page "$repo_root/CHANGELOG.md"    changelog.md    Changelog    3
page "$repo_root/SECURITY.md"     security.md     Security     4

echo "docs/: wrote index.md contributing.md changelog.md security.md"
