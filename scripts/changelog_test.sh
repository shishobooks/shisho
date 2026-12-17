#!/usr/bin/env bash
# Tests for scripts/lib/changelog.sh against a throwaway git repository.
# Run with: ./scripts/changelog_test.sh (or `mise test:scripts`).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=lib/changelog.sh
source "$SCRIPT_DIR/lib/changelog.sh"

FAILURES=0
fail() {
    echo "FAIL: $1" >&2
    FAILURES=$((FAILURES + 1))
}
assert_contains() {
    local haystack="$1" needle="$2" label="$3"
    if [[ "$haystack" != *"$needle"* ]]; then
        fail "$label: expected to find:"$'\n'"$needle"$'\n'"in:"$'\n'"$haystack"
    fi
}
assert_not_contains() {
    local haystack="$1" needle="$2" label="$3"
    if [[ "$haystack" == *"$needle"* ]]; then
        fail "$label: did not expect to find:"$'\n'"$needle"$'\n'"in:"$'\n'"$haystack"
    fi
}

REPO=$(mktemp -d)
trap 'rm -rf "$REPO"' EXIT
cd "$REPO"
git init -q -b master .
git config user.email test@example.com
git config user.name test
git config commit.gpgsign false

commit() {
    # commit <subject> [body]
    echo "$RANDOM" >> file.txt
    git add file.txt
    if [[ $# -gt 1 ]]; then
        git commit -q -m "$1" -m "$2"
    else
        git commit -q -m "$1"
    fi
}

commit "[Release] v0.0.1"
git tag v0.0.1

# An app release's tag, newer than the server's, is never the server's
# previous release.
if [[ "$(previous_release_tag)" != "v0.0.1" ]]; then
    fail "previous release: expected v0.0.1, got $(previous_release_tag)"
fi
commit "[Release] ios-v0.1.0"
git tag -a ios-v0.1.0 -m "Release ios-v0.1.0"
if [[ "$(previous_release_tag)" != "v0.0.1" ]]; then
    fail "previous release past an app tag: expected v0.0.1, got $(previous_release_tag)"
fi

SECTION=$(generate_changelog_section 0.0.2 v0.0.1..HEAD)
assert_not_contains "$SECTION" "ios-v0.1.0" "an app release in the server's changelog"
# No release commit is ever listed, the server's own included: a range with no
# previous tag starts at the first commit, which here is a server release.
commit "[Release] Move on from ios-v0.1.0 to 0.2.0"
FIRST=$(generate_changelog_section 0.0.1 HEAD)
assert_not_contains "$FIRST" "### Other" "release commits listed under Other"
assert_not_contains "$FIRST" "v0.0.1" "a server release in the changelog"
assert_not_contains "$FIRST" "Move on from" "an app version bump in the changelog"
commit "[Feature] Add dark mode (#1)" "## What changed

A fenced example of the heading must not start a section:

\`\`\`markdown
## BREAKING CHANGES
- not a real note
\`\`\`

Closes #1"
commit "[Fix]! Rename the test mode key (#2)" "## What changed

Nothing to see here.

## BREAKING CHANGES

Operators, read this first.

- **Test routes need their own key.** Hosts that set \`ENVIRONMENT=test\`
no longer get the test routes. Set \`SHISHO_TEST_MODE\` instead.
-	Tab after the dash.
1. Numbered items count too.
2) So does this style.
- Example config:

  \`\`\`yaml
  # a comment inside a fence is not a heading
  test_mode: true
  \`\`\`

A trailing paragraph becomes its own bullet.

## Test evidence

- This bullet must not leak into the breaking section."
commit "[Fix] Fix a typo (#3)" "### Breaking Change

Lowercase heading, singular noun and level three still count.
A paragraph note is kept, like the one on #595.

Fixes #30
Closes #3
Co-authored-by: Someone <someone@example.com>"
commit "[Backend]! Drop the legacy endpoint (#4)"
commit "Unprefixed commit (#5)"
commit "[Fix]Missing space after the category (#6)"
commit "[Docs] Heading only, no title marker (#7)" "## BREAKING CHANGES

### Config

- Nested under a deeper heading.

Closes #7"
commit "[Fix] Template syntax in a note (#8)" "## BREAKING CHANGES

- Set \`{{ .Env.HOME }}\` style values by hand now."

SECTION=$(generate_changelog_section 0.0.2 v0.0.1..HEAD)

# Section order and category lists still work, with the "!" stripped.
assert_contains "$SECTION" "## [0.0.2] - $(date +%Y-%m-%d)" "version heading"
# Lists are newest first, like git log, matching the existing changelog.
assert_contains "$SECTION" $'### Features\n- Drop the legacy endpoint (#4)\n- Add dark mode (#1)' "features list"
assert_contains "$SECTION" $'### Bug Fixes\n- Template syntax in a note (#8)\n- Missing space after the category (#6)\n- Fix a typo (#3)\n- Rename the test mode key (#2)' "bug fixes list"
assert_contains "$SECTION" $'### Documentation\n- Heading only, no title marker (#7)' "docs list"
assert_contains "$SECTION" $'### Other\n- Unprefixed commit (#5)' "other list"
assert_not_contains "$SECTION" "]! " "marker leaks into a category list"

# Breaking Changes comes first and lists every marked commit once, with only
# list items (and fences) copied from the body.
FIRST_HEADING=$(printf '%s\n' "$SECTION" | grep -m1 '^### ')
[[ "$FIRST_HEADING" == "### Breaking Changes" ]] || fail "breaking section is not first: $FIRST_HEADING"
EXPECTED_BREAKING='### Breaking Changes
- **Template syntax in a note (#8)**
  - Set `{{ .Env.HOME }}` style values by hand now.
- **Heading only, no title marker (#7)**
  - **Config**
  - Nested under a deeper heading.
- **Drop the legacy endpoint (#4)**
- **Fix a typo (#3)**
  - Lowercase heading, singular noun and level three still count.
    A paragraph note is kept, like the one on #595.
- **Rename the test mode key (#2)**
  - Operators, read this first.
  - **Test routes need their own key.** Hosts that set `ENVIRONMENT=test`
    no longer get the test routes. Set `SHISHO_TEST_MODE` instead.
  - Tab after the dash.
  - Numbered items count too.
  - So does this style.
  - Example config:
    ```yaml
    # a comment inside a fence is not a heading
    test_mode: true
    ```
  - A trailing paragraph becomes its own bullet.

### Features'
assert_contains "$SECTION" "$EXPECTED_BREAKING" "breaking section"
assert_not_contains "$SECTION" "must not leak" "later heading leaks into the breaking section"
assert_not_contains "$SECTION" "Fixes #" "Fixes line copied"
assert_not_contains "$SECTION" "Closes #" "Closes line copied"
assert_not_contains "$SECTION" "Co-authored-by" "trailer copied"
assert_not_contains "$SECTION" "not a real note" "fenced heading example started a section"
BREAKING_COUNT=$(printf '%s\n' "$SECTION" | grep -c '^- \*\*')
[[ "$BREAKING_COUNT" -eq 5 ]] || fail "expected 5 breaking commits, got $BREAKING_COUNT"

# No marker anywhere means no Breaking Changes heading at all.
QUIET=$(generate_changelog_section 0.0.2 v0.0.1..v0.0.1~0)
assert_not_contains "$QUIET" "### Breaking Changes" "empty range"
commit "[Docs] Plain docs change (#6)"
PLAIN=$(generate_changelog_section 0.0.3 HEAD~1..HEAD)
assert_not_contains "$PLAIN" "### Breaking Changes" "unmarked commit"

# Nested notes keep their hierarchy, two spaces per level whether the source
# indented by 2, 3 or 4, with wrapped lines (lazy or indented) and fences kept
# at their item's depth. A subheading still starts a new top-level bullet.
commit "[Fix]! Order CBZ pages naturally (#9)" "## BREAKING CHANGES

- CBZ pages are now counted in natural file name order, and macOS
metadata is no longer counted as a page.
  - **Affected files:** CBZ files whose page numbers are not
    zero-padded.
  - **If you do nothing:** on affected files:
    - chapter links open the wrong pages
    - **Select page** highlights a page other than the cover
  - **To fix a file:** choose **Rescan file**.
      - **Scan for new metadata** corrects the page count.
      - **Refresh all metadata** also detects chapters again.
  - Example sidecar:

    \`\`\`json
    {\"cover_page\": 0}
    \`\`\`

### Cache

- Reader pages cached under the old order are no longer served.
    - They stay on disk until the cache is cleared.
        - Admins can clear it from the settings page.
1. A numbered item with a child:
   - three-space child under a numbered item

Closes #638"
NESTED=$(generate_changelog_section 0.0.4 HEAD~1..HEAD)
EXPECTED_NESTED='### Breaking Changes
- **Order CBZ pages naturally (#9)**
  - CBZ pages are now counted in natural file name order, and macOS
    metadata is no longer counted as a page.
    - **Affected files:** CBZ files whose page numbers are not
      zero-padded.
    - **If you do nothing:** on affected files:
      - chapter links open the wrong pages
      - **Select page** highlights a page other than the cover
    - **To fix a file:** choose **Rescan file**.
      - **Scan for new metadata** corrects the page count.
      - **Refresh all metadata** also detects chapters again.
    - Example sidecar:
      ```json
      {"cover_page": 0}
      ```
  - **Cache**
  - Reader pages cached under the old order are no longer served.
    - They stay on disk until the cache is cleared.
      - Admins can clear it from the settings page.
  - A numbered item with a child:
    - three-space child under a numbered item

### Bug Fixes'
assert_contains "$NESTED" "$EXPECTED_NESTED" "nested breaking notes"
assert_not_contains "$NESTED" "Closes #" "Closes line copied from a nested note"
NESTED_BLOCK=$(printf '%s\n' "$EXPECTED_NESTED" | sed '1d;$d')

# Nesting follows CommonMark content columns, as the PR preview does: a child
# must reach its parent's text, so a 1-space line under "- " and a 2-space line
# under "1. " are siblings. An indented paragraph after a blank line belongs to
# the open item it reaches, and text right after a fence continues the fence's
# item rather than the deeper item before it.
commit "[Fix]! Edge cases in nested notes (#10)" "## BREAKING CHANGES

  - First item indented two spaces.
- Dedented item is a sibling, not a parent.
	- Tab-indented child.
 - One-space line is a sibling.
1. Numbered item.
  - Two spaces is short of the number's text, so a sibling.
- Item with a second paragraph:
  - Its child.

  The second paragraph belongs to the item, not the child.
- Set the new key:
  - On Docker:
    - in compose.yaml
  \`\`\`yaml
  new_key: true
  \`\`\`
  Then restart the server."
EDGES=$(generate_changelog_section 0.0.5 HEAD~1..HEAD)
EXPECTED_EDGES='### Breaking Changes
- **Edge cases in nested notes (#10)**
  - First item indented two spaces.
  - Dedented item is a sibling, not a parent.
    - Tab-indented child.
  - One-space line is a sibling.
  - Numbered item.
  - Two spaces is short of the number'"'"'s text, so a sibling.
  - Item with a second paragraph:
    - Its child.

    The second paragraph belongs to the item, not the child.
  - Set the new key:
    - On Docker:
      - in compose.yaml
    ```yaml
    new_key: true
    ```
    Then restart the server.

### Bug Fixes'
assert_contains "$EDGES" "$EXPECTED_EDGES" "nested note edge cases"

# A "## NOTICES" section lists the commit under "### Notices", after Breaking
# Changes and before the categories, with its bullets: a heads-up that asks
# nothing of the operator. It needs no title marker, never makes the commit
# breaking, and a commit with both sections is listed in both blocks, each with
# its own notes. The heading matches like the breaking one: any level, any
# case, singular or plural.
commit "[Feature] Bundle PDFium in the image (#11)" "## What changed

Stuff.

## Notices

- The Docker image grows by about 100 MB.

## Test evidence

- This bullet must not leak into the notices.

Closes #11"
commit "[Fix]! Both kinds of note (#12)" "## BREAKING CHANGES

- Act on this.

## Notice

- Just so you know."
commit "[Fix] Plain fix (#13)"
NOTICES=$(generate_changelog_section 0.0.6 HEAD~3..HEAD)
EXPECTED_NOTICES='### Breaking Changes
- **Both kinds of note (#12)**
  - Act on this.

### Notices
- **Both kinds of note (#12)**
  - Just so you know.
- **Bundle PDFium in the image (#11)**
  - The Docker image grows by about 100 MB.

### Features
- Bundle PDFium in the image (#11)'
assert_contains "$NOTICES" "$EXPECTED_NOTICES" "notices block"
assert_not_contains "$NOTICES" "must not leak into the notices" "later heading leaks into the notices"
assert_not_contains "$NOTICES" "Closes #11" "Closes line copied into the notices"
assert_not_contains "$NOTICES" "**Plain fix (#13)**" "unmarked commit listed as a notice"
assert_not_contains "$SECTION" "### Notices" "notices heading without a notice"

# A heading for one kind of section nested inside the other kind is part of
# that section, not a section of its own: it neither lists the commit twice
# nor makes a notice breaking.
commit "[Feature] Notice with a nested breaking heading (#14)" "## Notices

- The image grows.

### Breaking changes

- Only a subheading of the notice."
commit "[Fix]! Breaking with a nested notice heading (#15)" "## BREAKING CHANGES

- Act on this.

### Notice

- Only a subheading of the breaking change."
NESTED_KINDS=$(generate_changelog_section 0.0.7 HEAD~2..HEAD)
EXPECTED_NESTED_KINDS='### Breaking Changes
- **Breaking with a nested notice heading (#15)**
  - Act on this.
  - **Notice**
  - Only a subheading of the breaking change.

### Notices
- **Notice with a nested breaking heading (#14)**
  - The image grows.
  - **Breaking changes**
  - Only a subheading of the notice.

### Features'
assert_contains "$NESTED_KINDS" "$EXPECTED_NESTED_KINDS" "a section heading nested in the other kind"

# A fence closes only on a fence of its own character at least as long, as in
# CommonMark, so a heading or fence quoted inside a longer or different fence
# neither starts a section nor ends one.
commit "[Fix]! Fences inside fences (#16)" "## Details

~~~markdown
\`\`\`sh
## NOTICES
\`\`\`
~~~

### BREAKING CHANGES
- Rename OLD to NEW before upgrading.
- An example PR body:
  \`\`\`\`markdown
  \`\`\`yaml
  ## Notices
  Closes #42
  \`\`\`
  \`\`\`\`
- After the example."
FENCES=$(generate_changelog_section 0.0.8 HEAD~1..HEAD)
EXPECTED_FENCES='### Breaking Changes
- **Fences inside fences (#16)**
  - Rename OLD to NEW before upgrading.
  - An example PR body:
    ````markdown
    ```yaml
    ## Notices
    Closes #42
    ```
    ````
  - After the example.

### Bug Fixes'
assert_contains "$FENCES" "$EXPECTED_FENCES" "fences inside fences"
assert_not_contains "$FENCES" "### Notices" "a heading quoted in nested fences started a notice"

# A line of inline code is not a fence: a backtick fence's info string cannot
# hold a backtick. A run indented four or more spaces past the opening fence
# is content, not a closing fence.
commit "[Fix]! Lines that only look like fences (#17)" "\`\`\`before\`\`\`
\`\`\`after\`\`\`

## BREAKING CHANGES
- Rename OLD to NEW.

~~~markdown
    ~~~
## NOTICES
~~~
- Rename OLD2 to NEW2."
LOOKALIKES=$(generate_changelog_section 0.0.9 HEAD~1..HEAD)
assert_contains "$LOOKALIKES" $'### Breaking Changes\n- **Lines that only look like fences (#17)**\n  - Rename OLD to NEW.' "inline code taken for a fence"
assert_contains "$LOOKALIKES" "  - Rename OLD2 to NEW2." "an indented run closed a fence"
assert_not_contains "$LOOKALIKES" "### Notices" "an indented run closed a fence early"

# The release header picks the block back out of CHANGELOG.md for the right
# version only.
CHANGELOG="$REPO/CHANGELOG.md"
{
    printf '# Changelog\n\n## [Unreleased]\n\n'
    printf '## [0.0.30] - 2026-01-03\n\n### Notices\n- **Only a notice**\n  - Nothing to do.\n\n### Features\n- Only a notice\n\n'
    printf '%s\n\n' "$NOTICES"
    printf '%s\n\n' "$NESTED"
    printf '%s\n\n' "$SECTION"
    printf '## [0.0.20] - 2026-01-02\n\n### Breaking Changes\n- **Prefix neighbour**\n  - Must not be picked for 0.0.2.\n\n'
    printf '## [0.0.1] - 2026-01-01\n\n### Breaking Changes\n- **Old entry**\n  - Must not be picked for 0.0.2.\n'
} > "$CHANGELOG"
BLOCK=$(changelog_block 0.0.2 "Breaking Changes" "$CHANGELOG")
assert_contains "$BLOCK" "- **Rename the test mode key (#2)**" "changelog block"
assert_not_contains "$BLOCK" "Old entry" "changelog block picks another version"
assert_not_contains "$BLOCK" "Prefix neighbour" "changelog block matches a version prefix"
assert_not_contains "$BLOCK" "### " "changelog block keeps a heading"
assert_not_contains "$BLOCK" "Add dark mode" "changelog block runs past the breaking block"
# The reader passes nested lines through unchanged, at every depth.
NESTED_FROM_FILE=$(changelog_block 0.0.4 "Breaking Changes" "$CHANGELOG")
assert_contains "$NESTED_FROM_FILE" "$NESTED_BLOCK" "nested changelog block"
assert_not_contains "$NESTED_FROM_FILE" "Rename the test mode key" "nested changelog block runs into the next version"
NOTICES_FROM_FILE=$(changelog_block 0.0.6 "Notices" "$CHANGELOG")
assert_contains "$NOTICES_FROM_FILE" "- **Bundle PDFium in the image (#11)**" "notices changelog block"
assert_not_contains "$NOTICES_FROM_FILE" "Act on this" "notices changelog block takes the breaking block"
assert_not_contains "$NOTICES_FROM_FILE" "### " "notices changelog block keeps a heading"
BREAKING_BEFORE_NOTICES=$(changelog_block 0.0.6 "Breaking Changes" "$CHANGELOG")
assert_not_contains "$BREAKING_BEFORE_NOTICES" "Just so you know" "breaking changelog block runs into the notices"
NONE=$(changelog_block 0.0.9 "Breaking Changes" "$CHANGELOG")
[[ -z "$NONE" ]] || fail "changelog block for a missing version should be empty"

HEADER=$(cd "$SCRIPT_DIR/.." && ./scripts/release-notes-header.sh 0.0.2 "$CHANGELOG")
assert_contains "$HEADER" '## Shisho {{ .Tag }}' "header keeps the install block"
assert_contains "$HEADER" $'### Breaking Changes\n\nRead these before upgrading.\n\n- **Template syntax in a note (#8)**' "header carries the block"
assert_contains "$HEADER" '`{{"{{"}} .Env.HOME }}`' "header escapes template braces"
assert_not_contains "$HEADER" '`{{ .Env.HOME }}`' "header leaves a raw template action"
assert_contains "$HEADER" 'ghcr.io/shishobooks/shisho:{{ trimprefix .Tag "v" }}' "header keeps its own template actions"
NESTED_HEADER=$(cd "$SCRIPT_DIR/.." && ./scripts/release-notes-header.sh 0.0.4 "$CHANGELOG")
assert_contains "$NESTED_HEADER" $'Read these before upgrading.\n\n'"$NESTED_BLOCK" "header carries the nested block"
NOTICES_HEADER=$(cd "$SCRIPT_DIR/.." && ./scripts/release-notes-header.sh 0.0.6 "$CHANGELOG")
assert_contains "$NOTICES_HEADER" $'### Breaking Changes\n\nRead these before upgrading.\n\n- **Both kinds of note (#12)**\n  - Act on this.' "header carries breaking changes beside notices"
assert_contains "$NOTICES_HEADER" $'### Notices\n\nNothing to do for these, but they are worth knowing before upgrading.\n\n- **Both kinds of note (#12)**\n  - Just so you know.\n- **Bundle PDFium in the image (#11)**' "header carries the notices"
assert_not_contains "$HEADER" "### Notices" "header notices without a notice"
NOTICES_ONLY_HEADER=$(cd "$SCRIPT_DIR/.." && ./scripts/release-notes-header.sh 0.0.30 "$CHANGELOG")
assert_contains "$NOTICES_ONLY_HEADER" $'### Notices\n\nNothing to do for these, but they are worth knowing before upgrading.\n\n- **Only a notice**\n  - Nothing to do.' "header with only notices"
assert_not_contains "$NOTICES_ONLY_HEADER" "Breaking" "header with only notices has a breaking block"
HEADER_NONE=$(cd "$SCRIPT_DIR/.." && ./scripts/release-notes-header.sh 0.0.9 "$CHANGELOG" 2> "$REPO/stderr.txt")
assert_not_contains "$HEADER_NONE" "Breaking" "header without a block"
assert_not_contains "$HEADER_NONE" "Notices" "header without a notices block"
assert_contains "$(cat "$REPO/stderr.txt")" "::warning::" "missing entry warning"

if [[ "$FAILURES" -gt 0 ]]; then
    echo "$FAILURES failure(s)" >&2
    exit 1
fi
echo "changelog_test: ok"
