# Plan: Show L1/L2/L3 verification levels in goals index and omit fake L1 fact counts (#50)

## Execution Steps
- [x] **Phase 1**: Populate `Goal.VerificationLevel` in `ScanGoals` and render distinct L1/L2/L3 badges (`reviewed 📜 (L1)`, `verified ✅ (L2)`, `audited 🛡️ (L3)`) in `goals/README.md` and terminal output (`PrintAuditTable`).
- [x] **Phase 2**: Print a concise post-L1 guidance line after markdown certification pointing to `sila goals certify <slug> --auto-run` for L2, and expose `verification_level` in `--json` output.
- [x] **Phase 3**: Omit hardcoded `facts_passed`/`facts_total` for `review_document` certifications in `certification.json` and add regression tests.
