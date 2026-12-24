#!/usr/bin/env python3
"""The changelog section of a release, and its GitHub release notes (docs/RELEASING.md).

    scripts/release/changelog.py rebuild <version> [--date YYYY-MM-DD] [--base REF]
        Rewrites CHANGELOG.md. Sections already released are copied from REF (default
        origin/main) exactly. Every other entry, wherever a merge left it, is grouped once
        under the version's Added / Changed / Removed / Fixed headings. Text before the
        first heading of the Unreleased (or version) section stays as the highlights.

    scripts/release/changelog.py notes <version>
        Prints the version's section as the GitHub release notes: highlights, then entries.

Only the standard library; reads nothing but CHANGELOG.md and, through git, REF's copy.
"""

import argparse
import datetime
import os
import re
import subprocess
import sys

REPO = "https://github.com/mraj602/watchyard"
# Keep a Changelog's order.
CATEGORIES = ["Added", "Changed", "Deprecated", "Removed", "Fixed", "Security"]
# GitHub refuses a release body over 125000 characters.
NOTES_LIMIT = 120000

SECTION = re.compile(r"^## \[([^\]]+)\]")
LINK = re.compile(r"^\[([^\]]+)\]: \S+$")


class Problem(Exception):
    pass


def split(text):
    """The preamble, the [(name, lines)] of the sections, and the link lines at the end."""
    lines = text.replace("\r\n", "\n").rstrip("\n").split("\n")
    end = len(lines)
    while end and (LINK.match(lines[end - 1]) or not lines[end - 1].strip()):
        end -= 1
    links = [l for l in lines[end:] if l.strip()]
    preamble, sections = [], []
    for line in lines[:end]:
        m = SECTION.match(line)
        if m:
            sections.append((m.group(1), [line]))
        elif sections:
            sections[-1][1].append(line)
        else:
            preamble.append(line)
    return preamble, sections, links


def trim(lines):
    a, b = 0, len(lines)
    while a < b and not lines[a].strip():
        a += 1
    while b > a and not lines[b - 1].strip():
        b -= 1
    return lines[a:b]


def parse(lines, strict=True):
    """A section (without its ## line) as (highlights, [(category, entry lines)], stray).

    An entry is a "- " line with the lines that belong to it: indented ones, blank lines
    between them, and fenced code. stray holds lines under a heading that are neither.
    strict refuses headings outside CATEGORIES (older releases have their own)."""
    intro, entries, stray = [], [], []
    category, entry, fenced = None, None, False

    def close():
        nonlocal entry
        if entry is not None:
            entries.append((category, trim(entry)))
        entry = None

    for line in lines:
        fence = line.lstrip().startswith("```")
        if fenced:
            (entry if entry is not None else intro).append(line)
            fenced = not fence
            continue
        if line.startswith("### "):
            close()
            category = line[4:].strip()
            if strict and category not in CATEGORIES:
                raise Problem("unknown heading %r: use one of %s" % (line, ", ".join(CATEGORIES)))
        elif category is None:
            intro.append(line)
            fenced = fence
        elif line.startswith("- "):
            close()
            entry = [line]
        elif entry is not None and (not line.strip() or line[0] in " \t"):
            entry.append(line)
            fenced = fence
        elif line.strip():
            close()
            stray.append(line)
    close()
    return trim(intro), entries, stray


def key(entry):
    return " ".join(" ".join(entry).split())


def rebuild(current, base, version, date):
    """The new CHANGELOG.md text, and messages about what was moved."""
    preamble, sections, links = split(current)
    _, base_sections, base_links = split(base)
    released = [(n, l) for n, l in base_sections if n != "Unreleased"]
    released_names = [n for n, _ in released]
    if version in released_names:
        raise Problem("%s is already released in the base changelog" % version)

    # What is already out: entries of released sections, and their other lines.
    out_entries, out_lines = set(), set()
    for _, lines in released:
        out_entries.update(key(e) for _, e in parse(lines[1:], strict=False)[1])
        out_lines.update(l.strip() for l in lines)
    # Entries still unreleased in the base are unreleased here too.
    groups, seen, intros, notes = {c: [] for c in CATEGORIES}, set(), [], []
    for name, lines in sections:
        intro, entries, stray = parse(lines[1:], strict=False)
        if name in released_names:
            lost = [l for l in intro + stray if l.strip() and l.strip() not in out_lines]
        else:
            lost = stray
            if intro and intro not in intros:
                intros.append(intro)
        if lost:
            raise Problem("in section [%s], these lines are not part of a list entry; move them "
                          "by hand:\n  %s" % (name, "\n  ".join(lost)))
        for category, entry in entries:
            k = key(entry)
            if k in out_entries and name not in released_names:
                notes.append("left out, a released section has the same entry: %.70s" % entry[0])
            if k in out_entries or k in seen:
                continue
            if category not in CATEGORIES:
                raise Problem("unreleased entry under %r: use one of %s:\n  %s"
                              % ("### " + category, ", ".join(CATEGORIES), entry[0]))
            seen.add(k)
            groups[category].append(entry)
            if name in released_names:
                notes.append("moved out of released [%s] (%s): %.70s" % (name, category, entry[0]))
    if not seen:
        raise Problem("no unreleased entries: nothing to release")

    section = ["## [%s] - %s" % (version, date)]
    for intro in intros:
        section += [""] + intro
    for category in CATEGORIES:
        if groups[category]:
            section += ["", "### " + category, ""]
            for entry in groups[category]:
                section += entry

    out = trim(preamble) + ["", "## [Unreleased]", ""] + section
    for _, lines in released:
        out += [""] + trim(lines)

    kept = [l for l in base_links if LINK.match(l).group(1) not in ("Unreleased", version)]
    previous = released_names[0] if released_names else None
    new_links = ["[Unreleased]: %s/compare/v%s...HEAD" % (REPO, version)]
    if previous:
        new_links.append("[%s]: %s/compare/v%s...v%s" % (version, REPO, previous, version))
    else:
        new_links.append("[%s]: %s/releases/tag/v%s" % (version, REPO, version))
    # Link definitions that entries use, not only the versions' compare links.
    known = {"Unreleased", version} | {LINK.match(l).group(1) for l in kept} | {n for n, _ in sections}
    own = [l for l in dict.fromkeys(links) if LINK.match(l).group(1) not in known]
    out += [""] + new_links + kept + own
    return "\n".join(out) + "\n", notes


def unwrap(lines):
    """GitHub shows a release body's line breaks, so join the hard-wrapped lines."""
    out, fenced, joinable = [], False, False
    for line in lines:
        text = line.strip()
        fence = text.startswith("```")
        if fenced or fence:
            out.append(line)
            fenced = fenced != fence
            joinable = False
        elif not text or text.startswith(("#", "|", ">")):
            out.append(line)
            joinable = False
        elif joinable and not re.match(r"([-*+]|\d+\.) ", text):
            out[-1] += " " + text
        else:
            out.append(line.rstrip())
            joinable = True
    return out


def release_notes(changelog, version):
    _, sections, _ = split(changelog)
    found = dict(sections)
    for name in (version, version.split("-")[0]):
        if [n for n, _ in sections].count(name) > 1:
            raise Problem("CHANGELOG.md has more than one section [%s]: join them" % name)
    # A pre-release (1.5.0-rc.1) without its own section uses the version's.
    lines = found.get(version) or found.get(version.split("-")[0])
    if lines is None or not trim(lines[1:]):
        raise Problem("CHANGELOG.md has no section for %s (run: changelog.py rebuild %s)"
                      % (version, version))
    body = "\n".join(unwrap(trim(lines[1:])))
    # Relative links do not resolve on a release page.
    body = re.sub(r"\]\((?!https?://|#|mailto:)([^)\s]+)\)",
                  lambda m: "](%s/blob/v%s/%s)" % (REPO, version, m.group(1)), body)
    footer = ("\n\nThe desktop packages are unsigned: see [Unsigned builds on macOS and Windows]"
              "(%s/blob/v%s/docs/guide/desktop.md#unsigned-builds-on-macos-and-windows).\n"
              % (REPO, version))
    if len(body) + len(footer) > NOTES_LIMIT:
        cut = body.rfind("\n", 0, NOTES_LIMIT - 500)
        body = body[:cut] + "\n\n… [Full changelog](%s/blob/v%s/CHANGELOG.md)" % (REPO, version)
    return body + footer


def main(argv):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("command", choices=["rebuild", "notes"])
    ap.add_argument("version", help="with or without a leading v")
    ap.add_argument("--date", default=datetime.date.today().isoformat())
    ap.add_argument("--base", default="origin/main", help="the ref that holds the released sections")
    args = ap.parse_args(argv)
    version = args.version.removeprefix("v")
    if not re.fullmatch(r"\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?", version):
        ap.error("bad version: " + args.version)
    root = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
    path = os.path.join(root, "CHANGELOG.md")
    with open(path, encoding="utf-8") as f:
        current = f.read()
    try:
        if args.command == "notes":
            sys.stdout.buffer.write(release_notes(current, version).encode("utf-8"))
            return 0
        base = subprocess.run(["git", "-C", root, "show", args.base + ":CHANGELOG.md"],
                              capture_output=True, check=False)
        if base.returncode:
            raise Problem("cannot read %s:CHANGELOG.md: %s" % (args.base, base.stderr.decode().strip()))
        text, notes = rebuild(current, base.stdout.decode("utf-8"), version, args.date)
    except Problem as e:
        print("changelog.py: %s" % e, file=sys.stderr)
        return 1
    with open(path, "w", encoding="utf-8", newline="\n") as f:
        f.write(text)
    for n in notes:
        print(n, file=sys.stderr)
    print("CHANGELOG.md: rebuilt [%s]; check `git diff` before committing" % version, file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
