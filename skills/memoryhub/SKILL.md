---
name: memoryhub
description: Read distilled shared knowledge from ~/.memoryhub/shared/ (and recent local raw notes if needed) and capture raw session memories (with metadata and Summary) to ~/.memoryhub/spaces/<space-id>/. Use at the start of a task to recall context/preferences and at the end of a task (or when key decisions, pitfalls, or facts emerge) to persist raw memories.
---

# memoryHub Memory Skill (Read & Write)

This skill gives an Agent the full local memory loop over the user's `memoryHub` directories:
1. **Consume (Read)** distilled cross-machine knowledge from `~/.memoryhub/shared/`.
2. **Capture (Write)** raw, high-signal session memories to `~/.memoryhub/spaces/<space-id>/`.

- **Distillation / cleaning happens on the Hub**, not here. Keep local writes **raw, fast, and faithful**.
- **Transport happens automatically** via the background `memoryhub daemon`. Never run `git commit` or `memoryhub` sync commands when saving a memory.

---

## Directory Contract

- **Read shared knowledge (read-only)**: `~/.memoryhub/shared/`
  - Primary source of distilled, cross-machine knowledge, user preferences, and verified conventions.
  - **Never** write to `~/.memoryhub/shared/` on a normal node (it is read-only `0444`).
- **Write raw memories (read-write)**: `~/.memoryhub/spaces/<space-id>/`
  - Discover available spaces via `ls ~/.memoryhub/spaces/` (e.g. `work-notes`).
  - If `MEMORYHUB_SPACE` is specified in context, use that space; otherwise use the primary space (if only one exists, use it; if multiple exist and ambiguous, pick the closest match or ask briefly).
  - If `~/.memoryhub/spaces/` does not exist, skip memory capture and do not invent directories.

---

## Part 1: When & How to Read (Consume)

### When to Read (Signal-Triggered Only)
Do **not** scan memory directories on every task. Read `~/.memoryhub/shared/` only when a clear signal appears:
1. **Explicit history/preference reference** — the user mentions past decisions, habits, other machines, or prior context (e.g. "按我之前的习惯", "之前那台机器", "上次踩过的坑", "continue from...").
2. **Infrastructure / cross-project decisions** — deploying to personal servers (e.g. Lighthouse), choosing personal tooling/stack, or reusing personal conventions.
3. **Ambiguous preference check** — facing a choice where the user's established preference would avoid guessing or asking repeatedly.

### How to Read Progressively (Avoid Scanning)
1. **Start at the root index**: check `~/.memoryhub/shared/Index.md` first (1 file read). Follow links and "when to read" notes down `Index.md -> <topic>/Index.md -> <doc>.md`.
2. **Fallback when `Index.md` does not exist yet**: run a targeted keyword search (`rg -i "<keyword>" ~/.memoryhub/shared/`) and read only matched files.
3. **Recent local fallback**: if nothing relevant is in `shared/` and the user refers to very recent work done on this same machine (not yet distilled by the Hub), search `~/.memoryhub/spaces/` by keyword (`rg -i "<keyword>" ~/.memoryhub/spaces/`).

---

## Part 2: When & How to Write (Capture)

Capture a raw memory **at the end of a task** (or right when a key takeaway is finalized) if the session produced any of:
1. **Decisions** — architectural, product, or workflow choices and why.
2. **Preferences** — user habits, tool choices, coding/communication preferences.
3. **Pitfalls** — non-obvious bugs, root causes, and verified fixes.
4. **Reusable Facts** — environment details, server roles, conventions likely needed in future sessions.

Skip trivial Q&A, one-off lookups, or ephemeral chatter.

---

## Raw File Naming & Format

Write one self-contained Markdown file per capture under a date directory to avoid overwrites and help Hub-side chronological cleaning:

```text
~/.memoryhub/spaces/<space-id>/YYYY-MM-DD/HHMM-<short-kebab-slug>.md
```

Use this minimal structure:

```markdown
---
created_at: <ISO-8601 timestamp with timezone, e.g. 2026-12-02T22:04:00+08:00>
node: <machine/node name if known, e.g. mac-local>
space: <space-id>
workspace: <current workspace path or project name>
kind: decision | preference | pitfall | fact | session
tags: [short-topic-tag]
---

## Summary
1–3 concise sentences capturing the core takeaway so Hub-side distillation can triage it quickly.

## Raw Details
- Preserve first-hand context, exact commands/errors, file paths, or trade-offs.
- Do not over-polish or merge into other files; leave deduplication and synthesis to the Hub.
```

---

## Guardrails

- **Never** store secrets, passwords, API keys, or private tokens in memory files.
- **Never** modify `~/.memoryhub/.internal/`.
- **Keep it unobtrusive**: write the file quietly as part of wrapping up, without interrupting the user's main workflow.
