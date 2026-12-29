# Which tests can Cardstack remove?

The audit reviewed 2,261 test declarations and 24 shell-test groups. It removed eight duplicate or self-confirming declarations, kept 17 cases with verified regression evidence, and kept seven cases whose history remains uncertain. It found no evidence for deleting half the suite.

## Results

Ten baseline rounds and ten after-change rounds completed. The after-change sample includes one E2E timeout; it is not a fully green repeat run. The later repair passes separate checks.

| Measurement | Before | After | Observed decrease |
| --- | ---: | ---: | ---: |
| Local main-suite median, ten rounds each | 735.135 s | 560.842 s | 23.7% |
| Local main-suite p90, nearest rank | 825.080 s | 595.550 s | 27.8% |
| CI shared-workflow elapsed interval | 498 s | 316 s | 36.5% |
| Backend CI workflow | 454 s | 255 s | 43.8% |
| E2E CI workflow | 497 s | 316 s | 36.4% |

Both full component verification gates passed, including the 126-case signed-in-required browser suite. The timed after-change run had 109 of 110 component commands pass. Round 9 timed out clicking Load more in the protected guest inventory retry test. A later test-only repair removes an extra retry trigger: scrolling starts page 2, so the test now waits for its failed response before the existing manual retry. A forced old schedule reproduced the timeout; the fixed schedule passed three times, followed by ten focused passes, the full spec and the full frontend gate. The failed benchmark round stays in the sample. Its exact request order remains unknown without a trace.

Local rounds run backend, frontend, Admin, E2E, six shell harnesses and the tools module in sequence. Host load and other Docker workloads varied. These are observed timings, not an isolated causal experiment.

CI compares the [initial PR E2E run](https://github.com/itsLeonB/cardstack/actions/runs/52502119944) and [Backend run](https://github.com/itsLeonB/cardstack/actions/runs/52502119880) with the [warm-cache E2E run](https://github.com/itsLeonB/cardstack/actions/runs/52510637114) and [Backend run](https://github.com/itsLeonB/cardstack/actions/runs/52510637289). Each CI phase has one sample. The initial PR already contains the five backend test cuts, before the signing-key and cache fixes. The cold-cache after interval was 446 seconds. Workflow wall time includes setup and teardown; overlapping workflows are not summed. The shared three-workflow interval and the full six-workflow after interval both finish at 316 seconds.

The timed after sample and warm CI sample precede that final retry-test repair. Separate checks verify the repair; they do not replace a benchmark round. [Machine-readable measurements](metrics.json) record revisions, round times, component medians, CI links and limits.

The eight cuts reduced test and support source from 79,686 to 79,585 lines. The later retry-test repair adds 12 net lines, leaving 79,597 lines across the same 307 files. Product source code did not change.

## What changed

| Change | Remaining proof |
| --- | --- |
| Remove four Collection handler forwarding tests | The real HTTP/Postgres flow checks ownership, create fields, list titles, status codes and persisted deletion. Direct auth and validation tests remain. |
| Remove one approval test backed by a locally implemented bucket map | The stronger approval flow checks exact read/embed/write bytes and the saved review and embedding. |
| Remove the crop helper-agreement test | The crop keeper checks concrete dimensions, both 1,444-byte buffers and sampled pixels. |
| Remove the old `/admin` internal route-ID assertion | The existing browser test opens `/admin` and checks the not-found page, shell and navigation. |
| Merge duplicate Cancel/re-enter checks | The keeper checks both cards unchecked and zero selected after Cancel and re-entry. |

Eleven deliberate bad production changes made the retained tests fail at the intended assertions. All mutation files returned to their original bytes. The audit kept overlay class guards, query-key assembly checks and facet parameter checks because their proposed replacements missed distinct behavior.

The measured setup cost, not the deletion count, guided the speed changes. Route tests now share one immutable RSA-2048 signing key. Their default fixture tokens last through a long integration run; explicit expired-token cases remain. CI now restores Go build caches for the real E2E worker fixture and saves changed-source build artifacts under job-specific cache keys. Race checks, uncached test execution, real Postgres and required signed-in browser coverage remain enabled.

## What the last 30 days show

The window is November 29, 2026, 06:00 UTC through December 29, 2026, 06:00 UTC. This PR’s later runs do not enter the historical counts.

| Measure | Result |
| --- | ---: |
| Completed CI workflow runs | 388, including 308 PR runs |
| Final-red workflow runs | 18, including 16 PR runs |
| PR runs with supported fixture or readiness defects | 4 / 308, or 1.30% |
| PR E2E workflows with a failed attempt followed by a passing retry | 14 / 56, or 25.0% |
| All E2E workflows with such retries | 18 / 77, or 23.4% |

All 77 E2E logs were available, including successful runs. Every retry-affected PR workflow ended green, so counting only red CI would miss these flakes. These are workflow counts, not distinct bugs or test cases.

The 18 final-red runs contain four product or mixed product/test failures, four manifest configuration failures, two migration failures, two lint/typecheck failures, four supported test-fixture/readiness failures and two accessibility reports. The product failures cover two occurrences of the same shared-Collection request-filter regression. The migration, manifest and static-check failures guard real release contracts; they are not junk tests.

The two accessibility reports remain separate from the proven test-defect rate. One later test repair waits for theme animations. The other reports a binder dialog contrast ratio of 3.2 where 4.5 is required; its settled-state versus transient cause remains unresolved. The audit kept these tests.

Local history review screened 296 session files from the main checkout and worktrees, then examined 1,006 filtered test-like command records. Commands are not a test-failure denominator. The 17 good cases include intentional red/green regression checks during development, not 17 production incidents. No recorded failure does not make a test disposable. Remote agent logs were not available.

## Decision records

- [Every test declaration](decisions.tsv): baseline path, line, name, decision, contract, keeper and historical case IDs
- [Verified good cases](good-tests.tsv): 17 exact cases with failing assertions and product-fix references
- [Protected uncertain cases](protected-tests.tsv): seven exact cases retained without a confirmed product-catch claim
- [Shell-test decisions](script-decisions.tsv): 24 assertion groups across seven scripts
- [Historical CI failures](ci-failures.tsv): all 18 final-red runs, observed causes, fixes and public run links

Paths and line numbers refer to baseline `c07cbe92afc0f9722c7b8d386a1ec7a649a4b90f`. TypeScript compiler and Go parser output define the declaration count. Parameter tables and loop-generated tests count once at source level; executed case totals differ. Historical labels apply only to the named cases, not every row in a table or every test in a file.

## Verification limits

The manual container-runtime harness passed ten separate baseline runs, including its 70-second idle, sandbox, authentication and restart checks. Its product and script inputs did not change. These separate runs do not form part of the continuous main-suite wall-time samples.

The CI cache change created five compressed Go snapshots totaling about 1.55 GB on its first PR run. Cache eviction and runner load can change later timings. Ten passing baseline rounds did not expose the timeout seen in the after-change sample. The source-coupled commit-guard harness remains kept and needs a separate boundary-test repair.
