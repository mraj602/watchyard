"""Tests for changelog.py: python3 scripts/release/changelog_test.py"""

import os
import unittest

import changelog

BASE = """# Changelog

Preamble.

## [Unreleased]

## [1.1.0] - 2026-02-01

The second one.

### Added

- **Old feature** that wraps onto
  a second line.

### Fixed

- Old fix.

## [1.0.0] - 2026-01-01

First.

[Unreleased]: https://github.com/mraj602/watchyard/compare/v1.1.0...HEAD
[1.1.0]: https://github.com/mraj602/watchyard/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/mraj602/watchyard/releases/tag/v1.0.0
"""

# As union merges leave it: new entries inside released sections, one twice.
MERGED = BASE.replace("## [Unreleased]\n", """## [Unreleased]

Highlights of the next one.

### Fixed

- New fix.

### Added

- New feature, see [the guide](docs/guide/desktop.md).

  A second paragraph.

  ```sh
- not an entry
  ```
""").replace("- Old fix.\n", """- Old fix.
- Stray fix.
- New fix.

### Changed

- Stray change
  on two lines.

### Added

- Old fix.
""")


class Rebuild(unittest.TestCase):
    def build(self, current=MERGED, base=BASE):
        return changelog.rebuild(current, base, "1.2.0", "2026-03-01")

    def test_groups_once_and_keeps_released_sections(self):
        text, notes = self.build()
        released = BASE[BASE.index("## [1.1.0]"):BASE.index("[Unreleased]: ")]
        self.assertIn(released, text)
        new = text[text.index("## [1.2.0] - 2026-03-01"):text.index("## [1.1.0]")]
        self.assertEqual(new, """## [1.2.0] - 2026-03-01

Highlights of the next one.

### Added

- New feature, see [the guide](docs/guide/desktop.md).

  A second paragraph.

  ```sh
- not an entry
  ```

### Changed

- Stray change
  on two lines.

### Fixed

- New fix.
- Stray fix.

""")
        self.assertIn("## [Unreleased]\n\n## [1.2.0]", text)
        self.assertEqual(len(notes), 2, notes)
        self.assertIn("[Unreleased]: %s/compare/v1.2.0...HEAD\n[1.2.0]: %s/compare/v1.1.0...v1.2.0\n[1.1.0]:"
                      % (changelog.REPO, changelog.REPO), text)

    def test_again_after_more_entries(self):
        first, _ = self.build()
        more = first.replace("- Stray fix.\n", "- Stray fix.\n- Late fix.\n")
        second, _ = self.build(current=more)
        self.assertEqual(second, more)

    def test_released_version_and_empty_release_are_refused(self):
        with self.assertRaisesRegex(changelog.Problem, "already released"):
            changelog.rebuild(MERGED, BASE, "1.1.0", "2026-03-01")
        with self.assertRaisesRegex(changelog.Problem, "nothing to release"):
            self.build(current=BASE)

    def test_text_that_would_be_lost_is_refused(self):
        for broken in (MERGED.replace("- Old fix.\n", "- Old fix.\nloose words\n", 1),
                       MERGED.replace("First.\n", "First.\nAdded to a released section.\n")):
            with self.assertRaisesRegex(changelog.Problem, "by hand"):
                self.build(current=broken)
        with self.assertRaisesRegex(changelog.Problem, "use one of"):
            self.build(current=MERGED.replace("### Changed", "### Misc"))

    def test_link_definitions_are_kept(self):
        text, _ = self.build(current=MERGED + "[guide]: https://example.org/guide\n")
        self.assertTrue(text.endswith("/releases/tag/v1.0.0\n[guide]: https://example.org/guide\n"), text)

    def test_entry_worded_like_a_released_one_is_named(self):
        text, notes = self.build(current=MERGED.replace("- New fix.\n", "- New fix.\n- Old fix.\n", 1))
        self.assertEqual(text.count("- Old fix."), 1)
        self.assertIn("left out, a released section has the same entry: - Old fix.", notes)

    def test_notes_refuse_a_version_with_two_sections(self):
        twice = BASE.replace("## [1.1.0]", "## [1.1.0] - 2026-02-01\n\n### Added\n\n- First.\n\n## [1.1.0]", 1)
        with self.assertRaisesRegex(changelog.Problem, "more than one section"):
            changelog.release_notes(twice, "1.1.0")

    def test_notes(self):
        text, _ = self.build()
        notes = changelog.release_notes(text, "1.2.0")
        self.assertTrue(notes.startswith("Highlights of the next one.\n\n### Added\n"), notes)
        self.assertIn("](%s/blob/v1.2.0/docs/guide/desktop.md)" % changelog.REPO, notes)
        self.assertIn("- Stray change on two lines.\n", notes)
        self.assertIn("  ```sh\n- not an entry\n  ```", notes)
        self.assertNotIn("Old fix", notes)
        self.assertIn("Unsigned builds", notes)
        self.assertIn("Highlights", changelog.release_notes(text, "1.2.0-rc.1"))
        with self.assertRaisesRegex(changelog.Problem, "no section"):
            changelog.release_notes(text, "9.9.9")

    def test_long_notes_fit_a_release_body(self):
        long = BASE.replace("- Old fix.\n", "- %s\n" % ("x" * 100) * 2000)
        self.assertLess(len(changelog.release_notes(long, "1.1.0")), 125000)

    def test_this_repository(self):
        """The real CHANGELOG.md parses, and every released section has notes."""
        root = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..")
        with open(os.path.join(root, "CHANGELOG.md"), encoding="utf-8") as f:
            text = f.read()
        for name, lines in changelog.split(text)[1]:
            changelog.parse(lines[1:], strict=name == "Unreleased")
            if name != "Unreleased":
                changelog.release_notes(text, name)


if __name__ == "__main__":
    unittest.main()
