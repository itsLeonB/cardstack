# Serena tool policy

Serena is an MCP server that exposes semantic, symbol-aware tools for reading, searching, and editing code. For every agent its tools are the PRIMARY tools for code work in this project. Built-in file tools are SECONDARY and must not be used on code files when a Serena equivalent exists.

## Who uses Serena

Everyone uses Serena: the orchestrator, the component agents and the advisor. Read this file before your first tool call on a code file.

- Before using Serena on code, compare the active project path in `initial_instructions` with `git rev-parse --show-toplevel` in the target checkout. A shell `cd` does not change Serena's project.
- If the paths differ, activate the target project when `activate_project` is available. Otherwise use built-in tools with absolute paths in the target checkout and report the fallback. Do not use Serena to read or edit that checkout until its active project matches.
- The advisor uses Serena for reads in its own checkout, and reads another worktree by absolute path with the built-in tools.

Research behind this: `.scratch/agent-tooling/research/serena-per-worktree-subagents.md`.

## Reaching the tools

- Serena's tools have Serena's own names (`initial_instructions`, `get_symbols_overview`, `find_symbol`, `replace_symbol_body`, ...). A harness adds its own prefix or namespace to them, so find each tool by its Serena name whatever the prefix, in your tool list or with the harness's tool search. If the harness puts MCP tools behind a proxy tool, call Serena's through it by the Serena name.
- If no Serena tool is listed, search for `serena initial_instructions` with the harness's tool search; tools can be deferred rather than absent. Use the Serena server, not another server's namespace. If discovery fails, try the harness's MCP connection mechanism and look again. If connection fails or the harness exposes no connection mechanism, record the failed operation and use built-in tools with absolute paths in the target checkout. Do not ask the user to enable tools before trying this fallback.
- Before your first code tool call, call `initial_instructions`.
- Call the project-activation tool (`activate_project`) only if it exists. Under a single-project setup the project is already active and the tool is absent.

## Mapping (use the right column, not the left)

Task                                    Tool to use
--------------------------------------  ----------------------------------------
See a code file's structure             get_symbols_overview
Read a specific symbol's body           find_symbol (include_body=true)
Find a symbol by name across the repo   find_symbol
Find references / callers               find_referencing_symbols
Find declarations / implementations     find_declaration / find_implementations
Edit a symbol's body                    replace_symbol_body
Insert near a symbol                    insert_before_symbol / insert_after_symbol
Pattern replace inside a file           replace_content
Rename / move / delete a symbol         rename_symbol / safe_delete_symbol
Diagnostics for a file or symbol        get_diagnostics_for_file

In Go, a method is a top-level symbol, not a child of its receiver type: `find_symbol` with `ClerkKeys/FindKey` returns nothing and `ClerkVerifier` at depth 1 lists no methods, so search the bare method name (`FindKey`) and narrow with `relative_path`. A `cat`, `head`, `tail`, `nl` or `sed -n` on a `.go`, `.ts` or `.tsx` file through Bash counts as a built-in read. That case is enforced: `.pi/extensions/deny-shell-code-read.ts` blocks `cat`, `head`, `tail`, `nl`, `sed` and the pagers on a code file, and blocks `sed -i` on one, naming the Serena tool to use instead. Name `SERENA_OK=1` in the command for the exceptions below.

Built-in read/edit/glob/grep are permitted on code files ONLY when:

- Serena has been tried on the target and failed, or its active project does not match the target checkout.
- The file is not parseable as code.
- You need a regex search across many files that the symbolic tools cannot express. Grep is acceptable as a discovery step, but follow-up reads and edits on matched code files still go through Serena.
- You need a few lines and a symbolic read would be overkill.
- You have to read the whole file for some reason.

Built-in read/edit/glob are fine for non-code files: markdown, JSON, YAML, TOML, `.env`, config files, lockfiles, `go.mod`/`go.sum`, `package.json`, plain text, images.

Use file diagnostics to investigate a specific fault. For final checks across changed files, use the component's required verification gates instead of a per-file diagnostic sweep. Keep every full verification gate in `docs/agents/testing.md`.

## Required workflow before editing code

1. `get_symbols_overview` on the target file (skip if already done this session).
2. `find_symbol` with `include_body=true` for the specific symbols you will touch.
3. Edit with `replace_symbol_body`, `insert_before_symbol`, `insert_after_symbol`, or `replace_content`. Never use the built-in edit tool on a code file when one of these fits.

**Collision guard:** Method names can collide with interface members (e.g., `SharedWishlistService/ListEntries` method vs interface member). Before `replace_symbol_body`, verify the target symbol is the implementation, not the interface declaration — use `find_symbol` with `relative_path` to disambiguate, or use `replace_content`/`write` for colliding names.
