# Maintenance catalog changes

## 2026-12-26.1

The first offline catalog has 166 rules from 172 exact reviewed facts in the frozen r1 and r2 handoffs. It includes 110 automobile rules, 39 motorcycle rules and 17 bicycle rules. The separately sourced identity index has 1,109 model-year entries, of which 1,052 come from the EPA MY2024 carline extract and 57 from manufacturer evidence. An identity can support manual setup without any verified schedule.

The independent projection review checked every rule against pinned review records, source locators, exact scope, effects and original units. The local handoff retained evidence receipts and citations. Original publisher documents were outside the review run. The release SHA-256 is `1669c085872d74442a3fbf5d1935882fff99861a96bba2876b772d39f84b715c`. The package test rejects unreviewed changes to the bundled bytes.

The release holds all 98 excluded originals. It also holds source groups whose publication scope is unresolved, the R 1300 GS intervals that need an unsupported first-service range, Shimano brake-pad entries with unresolved edition locators, and Volvo BEV rows whose source calls for a fluid test. The held research remains separate from the runtime catalog. None of the original manuals, media, service tables, bulk manufacturer feed or privately reviewed source files ships with Homebox.

To reproduce the release, run `scripts/build_release.py` from this directory with the original frozen handoff directory and the pinned independent TSV as inputs. Pass `--audit-output` with a private location for the candidate dispositions. Use `--check` to validate existing release bytes. The script verifies both manifests and their inputs before projecting data and performs no network requests.
