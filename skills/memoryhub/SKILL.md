---
name: memoryhub
description: Capture raw session memories (with metadata and Summary) to the local memoryHub writable space (~/.memoryhub/spaces/<space-id>/) and read distilled shared knowledge from ~/.memoryhub/shared/. Use at the end of a task/conversation or whenever important decisions, preferences, pitfalls, or reusable facts emerge.
---

# memoryHub Raw Memory Capture

This skill lets an Agent **read shared knowledge** and **write raw, high-signal memories** into the user's local `memoryHub` directories.

- **Distillation / cleaning happens on the Hub**, not here. Keep local writes **raw, fast, and faithful**.
- **Transport happens automatically** via the background `memoryhub daemon`. Never run `git commit` or `memoryhub` sync commands when saving a memory.

---

## Directory Contract

- **Read shared knowledge (read-only)**: `~/.memoryhub/shared/`
  - Check here when you need cross-machine background, user conventions, or distilled knowledge.
  - **Never** write to `~/.memoryhub/shared/` on a normal node (it is read-only `0444`).
- **Write raw memories (read-write)**: `~/.memoryhub/spaces/<space-id>/`
  - Discover available spaces via `ls ~/.memoryhub/spaces/` (e.g. `work-notes`).
  - If `MEMORYHUB_SPACE` is specified in context, use that space; otherwise use the primary space (if only one exists, use it; if multiple exist and ambiguous, pick the closest match or ask briefly).
  - If `~/.memoryhub/spaces/` does not exist, skip memory capture and do not invent directories.

---

## When to Write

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
