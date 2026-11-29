# 05: Host series logos and Expansion Set covers

**What to build:** Existing Series and Expansion Set assets gain durable hosting and visible progress in the Admin workflow. Failed logos or covers can be retried without blocking Card images or later scanning work.

**Blocked by:** 02 — Run missing-card-image hosting from Admin.

**Status:** ready-for-agent

### Asset behavior

- [ ] Add Series-logo and Expansion Set-cover work using current hosting, pre-sizing, key and display-fallback conventions. Reuse catalog rows already available; do not require new ingestion code to demonstrate this slice.
- [ ] Keep their work and outcomes independent from Card-image completion. A failed logo or cover must not become a global prerequisite for supported Card work.
- [ ] Persist progress and safe item errors and show them in the existing Admin run view. Skip valid completed work and preserve successful assets across restart.
- [ ] Apply the shared five-total-attempt policy to ordinary temporary errors and allow failed-only retry. Recheck current asset ownership and eligibility before a delayed write.
- [ ] Preserve Source metadata, useful Collector-only logos, Published settings and the existing logo/cover fallback while hosting derived assets.

### Verification

- [ ] Extend the real-worker/Postgres harness with controlled object-store and image-tool inputs. Cover an already hosted asset, a missing asset, a failed asset beside successful Card work, and restart/retry without repeating completed work.
- [ ] Retain required image validation and pre-sizing checks at their current contract owner rather than duplicating them as workflow-internal assertions.
- [ ] Keep the existing manual image-tool entry points compatible with shared active-workflow protections. Verify in the accepted tooling environment, not a hand-provisioned host setup.
