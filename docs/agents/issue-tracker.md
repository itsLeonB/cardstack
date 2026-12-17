# Issue tracker: Plane

Issues and specs live in Plane’s **Cardstack** project, identifier `CARD`. Use Plane MCP for all tracker operations.

## Select the project

Resolve the workspace and project through Plane MCP before reading or writing issues. Confirm both the project name `Cardstack` and identifier `CARD`; use the returned IDs for later calls. If the match is missing or ambiguous, ask for the project URL.

If Plane MCP is unavailable or access fails, report the block. Do not create a replacement issue in GitHub or `.scratch/`.

## Publish issues and specs

Create issues in the Cardstack project. Put the spec in a parent issue’s description and link implementation issues as children. Use Plane descriptions, comments, states, labels, and blocking links rather than local files.

Use the label mapping in `triage-labels.md`; check existing project labels before creating a missing label. Read the project’s workflow states before setting a state.

Return each created or updated issue’s `CARD-<number>` identifier and Plane URL.

## Fetch a ticket

Resolve `CARD-<number>` to the matching issue in the Cardstack project through Plane MCP. Use its returned internal ID for later calls; the sequence number is not the internal ID. Read its description, comments, parent, children, and blocking links as needed for the task.

## Wayfinding operations

Use a parent issue as the map, with Notes, Decisions-so-far, and Fog sections in its description. Create one child issue per question.

- **Type**: record `research`, `prototype`, `grilling`, or `task` in the child description.
- **Blocking**: use Plane blocking links. A child is unblocked when all its blockers are complete.
- **Frontier**: select open, unblocked, unclaimed children, lowest sequence number first.
- **Claim**: assign the child to the acting account and set its in-progress state before work. If that account is unknown, ask before claiming.
- **Resolve**: add the answer as a comment, set the completed state, and add a short answer with the child’s link to Decisions-so-far.

## Existing local files

Keep existing `.scratch/` issues and specs as history. Read a local file when explicitly referenced; do not migrate or delete it unless asked. Track new work in Plane.
