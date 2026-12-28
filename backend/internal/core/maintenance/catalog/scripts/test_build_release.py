"""Synthetic release-projection tests; never require private frozen evidence."""

import unittest

from build_release import build, comparable_scope, scope_overlap


class InitialHoldTests(unittest.TestCase):
    def record(self, **changes):
        row = dict(
            id="fixture-recurring", publisher="Triumph Motorcycles Limited",
            state="independently_reverified_addition", basis="rolling",
            kind="motorcycle", make="Fixture Make", model="Synthetic Model",
            market="US", years=[2025], normalized_operation_id="engine_oil.replace",
            selectors={"handbook_market": "US", "model_code": "Fixture ABC"},
            conditions=[], logic="single", triggers=[{"metric": "calendar", "values": {"month": 12}}],
            source_title="Synthetic fixture", source_edition="Fixture edition",
            source_url="https://api.triumphtechnicalinformation.com/synthetic-fixture",
            locator="Fixture section", original_evidence_sha256="a" * 64,
            reviewed_on="2026-01-01", reviewer="Fixture reviewer",
        )
        row.update(changes)
        return row

    def project(self, held):
        candidate = self.record()
        # The frozen exclusion invariant is part of build(); placeholders are
        # synthetic and never projected as source facts.
        originals = {f"excluded-fixture-{i}": {} for i in range(98)}
        r1 = {"rules": originals, "preview_fixtures": []}
        r2 = {"blocked_original_rule_ids": list(originals), "records": [held, candidate]}
        audit = {candidate["id"]: {"verdict": "OK", "fingerprint": candidate["original_evidence_sha256"]}}
        return build(r1, r2, {"observations": []}, audit)

    def held(self, **changes):
        return self.record(id="fixture-initial", state="held_applicability", basis="initial", **changes)

    def test_initial_hold_uses_runtime_selector_normalization(self):
        for changes in (
            {"selectors": {"handbook_market": "US", "model_code": "fixture abc"}},
            {"selectors": {"model_code": "  FIXTURE\t abc  "}},
            {"make": "fixture make", "model": "SYNTHETIC   model", "market": "U.S."},
        ):
            with self.subTest(changes=changes):
                bundle, dispositions = self.project(self.held(**changes))
                self.assertEqual(dispositions["fixture-recurring"], "overlapping applicability hold")
                self.assertEqual(bundle["rules"], [])

    def test_distinct_scopes_are_not_held(self):
        for changes in (
            {"selectors": {"model_code": "Fixture XYZ"}},
            {"years": [2024]}, {"market": "CA"},
            {"make": "Other Make"}, {"model": "Other Model"},
            {"kind": "automobile"}, {"normalized_operation_id": "vehicle.inspect"},
        ):
            with self.subTest(changes=changes):
                bundle, dispositions = self.project(self.held(**changes))
                self.assertEqual(dispositions["fixture-recurring"], "projected")
                self.assertEqual(len(bundle["rules"]), 1)
                self.assertEqual(bundle["rules"][0]["applies"]["confirm"]["modelCode"], "Fixture ABC")

    def test_go_simple_unicode_lowercase_and_whitespace(self):
        # Go strings.ToLower uses simple rune mapping, not Python's contextual
        # lowercasing or full casefold. Go Fields also retains U+001C.
        for left, right, overlaps in (
            ("ΟΣ", "οσ", True), ("İ", "i", True),
            ("X\u00a0Y", "x y", True), ("X\x1cY", "x y", False),
            ("Straße", "STRASSE", False), ("motor oil", "motoroil", False),
            ("A", "B", False),
        ):
            with self.subTest(left=left, right=right):
                a = self.record(selectors={"model_code": left})
                b = self.held(selectors={"model_code": right})
                self.assertEqual(scope_overlap(a, b), overlaps)
        self.assertTrue(scope_overlap(self.record(selectors={"engine_cc": 500}), self.held(selectors={"engine_cc": 500})))
        self.assertFalse(scope_overlap(self.record(selectors={"engine_cc": 500}), self.held(selectors={"engine_cc": 600})))
        self.assertTrue(scope_overlap(self.record(selectors={"engine_cc": 500}), self.held(selectors={"model_code": "Other"})))
        self.assertEqual(comparable_scope(self.record(make="Fixture İ")), comparable_scope(self.held(make="fixture i")))


if __name__ == "__main__":
    unittest.main()
