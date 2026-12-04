# 02: Remember source records

**What to build:** An Admin can see which platform records describe a Card, and both ingesters reuse saved source identity rather than insert the same known source again. Safe existing matches share one Card without forcing uncertain identities.

**Blocked by:** None (can start immediately).

**Status:** ready-for-agent

**Spec coverage:** User stories 1, 2, 3, 4, 5, 8, 9, 10, 18, 30, 73 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** Keep current public routing and printed-number constraints intact. Hold ambiguous or unproven links; do not merge existing Cards or guess legacy image provenance.

- [ ] Persist Card Source Records by Source and actual upstream record ID, retaining source-native displayed numbers, source references, accepted Card links and unresolved observations. Do not derive upstream IDs from printed numbers.
- [ ] Route both manual and durable ingestion writes through the same domain identity rules. Preserve existing source-limited command intent, filters, dry-run behavior, admission and metadata protections.
- [ ] Automatically reuse saved links and safe unique equivalent-number matches within the correct Expansion Set. Preserve full nonnumeric source numbers and established set-code aliases.
- [ ] Hold reused-number, multi-match and unproven legacy identities without creating temporary Cards or overwriting existing Cards. A newly observed source record must not silently reassign an already-linked record.
- [ ] Keep match/create decisions serialized under the existing owning-set transaction discipline. Source-record uniqueness must prevent conflicting attachments, and all writes recheck current ownership.
- [ ] Expose linked and unresolved source evidence through the authenticated Admin catalog interface without sending raw source pages or private holdings to public readers.
- [ ] Extend the workflow/worker/Postgres feature seam to run the production identity-write path with controlled source inputs. Prove rerun idempotency, numeric equivalence, nonnumeric preservation, Admin protection and real ambiguity.
- [ ] Reproduce the DAR energy plus unrelated numeric Collector-created Card case, including a numeric Card later promoted to Asia metadata. A true known exact identity must not fail because of that unrelated Card.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.
