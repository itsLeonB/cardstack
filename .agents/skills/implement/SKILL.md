---
name: implement
description: "Implement a piece of work based on a spec or set of tickets."
disable-model-invocation: true
---

Implement the work described by the user in the spec or tickets.

If the user passes a ticket reference, fetch it from the issue tracker and state its title before starting. If the reference is ambiguous, ask.

Call the Skill tool with "tdd" where possible, at pre-agreed seams.

Follow [the central testing policy](../../../docs/agents/testing.md) for checks, hooks and completion gates.

1. Run focused checks during implementation, then make a checkpoint commit on the current branch.
2. Call the Skill tool with "code-review" for independent review. Get user confirmation on review issues before fixing them. Rerun affected tests and commit fixes on top.
3. Run full verification on the unchanged final source after review and fixes, as the central testing policy requires.
