# Catalog Attempt reports are not restart checkpoints

A single set of totals hides which Source failed and loses the previous result on restart. Keep a structured report for each Catalog Attempt indefinitely, with safe failure details and progress grouped by purpose rather than execution order. For example, an image repair during ingestion counts once under Card image hosting.

A report can be incomplete or stale. Restart must still use the worker’s checkpoints, saved catalog state and provider job records, not report counts or a missing heartbeat. This preserves the recovery rules in ADR-0031 and prevents a failed report write from triggering another paid submission.
