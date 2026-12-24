import unittest
from core_update import decide, parse_version


class DecideTest(unittest.TestCase):
    def test_patch_and_minor_auto_update(self):
        self.assertEqual(decide("1.14.11", "1.14.12")[0], "update")
        self.assertEqual(decide("v5.0.0", "v5.1.0")[0], "update")
        self.assertEqual(decide("v0.17.3", "v0.18.0")[0], "update")

    def test_major_held_for_review(self):
        self.assertEqual(decide("1.14.11", "2.0.0")[0], "hold")

    def test_prerelease_and_draft_skipped(self):
        self.assertEqual(decide("1.14.11", "1.15.0-beta.1")[0], "skip")
        self.assertEqual(decide("1.14.11", "1.15.0", prerelease=True)[0], "skip")
        self.assertEqual(decide("1.14.11", "1.15.0", draft=True)[0], "skip")

    def test_no_newer_version_skipped(self):
        self.assertEqual(decide("v26.11.9", "v26.11.9")[0], "skip")
        self.assertEqual(decide("16.0.4", "16.0.3")[0], "skip")

    def test_parse(self):
        self.assertEqual(parse_version("v1.20260501.0")[0], (1, 20260501, 0, 0))
        self.assertTrue(parse_version("1.15.0-rc.1")[1])


if __name__ == "__main__":
    unittest.main()
