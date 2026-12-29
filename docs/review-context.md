# Review context

A review that only sees the changed lines misses the point of the project. GitDeck therefore sends the project's own documents with every review, and lets you keep one short file written for the reviewer: `.gitdeck/review.md`.

## What a review reads

| Source | Read from | Cap |
|---|---|---|
| `.gitdeck/review.md` | the base revision (before the change) | 8 KB |
| `AGENTS.md`, `CLAUDE.md`, `CONTRIBUTING.md` | the base revision | 8 KB each |
| `README.md` | the base revision, badges and images removed | 6 KB |
| Changed code | the change, widened to whole functions | 80 KB (quick), 180 KB (full) |

- All documents together stay under 24 KB (quick summary) or 32 KB (full report).
- They are read **as they were before the change**, so a commit cannot rewrite the rules it is reviewed by. A document the change itself adds is sent marked **unverified**.
- Code takes the size budget first, then tests, then documentation.
- Secret-like values are redacted, and files with sensitive names are never sent.
- The **What the AI saw** panel under each report lists every document and changed file: sent in full, cut or left out. When something is missing, the report says so next to the risk level.

## Findings are checked

Reports split findings into **Definite issues** and **Questions and guesses**, and ask the model to quote the line each one is about. GitDeck looks for that line in the change or in the file. A finding whose quote is not there, or has no quote, is marked **Unverified**. A found quote proves the line exists, not that the model is right about it.

## The context file

Open it from **Review context** (next to the AI buttons, in the review window, or in the model menu). You can edit it, compare it with the saved version, reset it to the template, or draft it from the code.

**Save** writes the file into the working tree only. It shows up in Changes and you commit it yourself. Because reviews read the base revision, an edit applies to reviews of *later* changes once it is committed. Until then it is sent as unverified when the change under review adds it.

### Structure

```markdown
---
version: 1
generated_by: manual
model: none
date: 2026-01-31
---

# Review context

## Project summary
## Architecture and key modules
## Conventions
## Must-never rules / invariants
## Security-sensitive areas
## Public API and compatibility
## Testing expectations
## Low-priority or ignored paths
## Review focus
```

| Section | What belongs there |
|---|---|
| Project summary | What the project is and who uses it, in two or three sentences. |
| Architecture and key modules | The main parts and what each does, with their paths in backticks. |
| Conventions | Errors, naming, layering, where tests live, commit style. |
| Must-never rules / invariants | Things a change must never do or break. The most useful section. |
| Security-sensitive areas | Authentication, secrets, outside input, running commands, file access. |
| Public API and compatibility | Endpoints, config keys, file formats, database schema others depend on. |
| Testing expectations | What must be tested and how to run the tests. |
| Low-priority or ignored paths | Generated, vendored or example code. |
| Review focus | What you want a reviewer to look at first. |

### Rules

- **Short**: about 8 KB. A longer file is cut when it is sent.
- **Facts only**: what the code and documents show. No guesses, no generic advice.
- **Real paths**: paths in backticks must exist in the repository.
- **No secrets**: the file is committed and sent to the AI provider.

The editor checks these as you type and warns about: missing front matter or a front matter field, a missing or empty section, a file that is too long, a path that does not exist, and secret-like strings. Warnings never block saving. A bare file name (`handlers.go`) is accepted when a file of that name exists; a partial path (`server/handlers.go`) is reported. Globs such as `web/**/*.tsx` are accepted when something matches.

## Generate from code

Pick a model (a stronger one than your review model pays off here) and click **Generate from code**. GitDeck sends:

- the list of tracked paths,
- the existing context file, `AGENTS.md`, `CLAUDE.md`, `CONTRIBUTING.md` and the README,
- manifests (`go.mod`, `package.json`, `Makefile` and the like) and entry files (`main.go`, `server.ts`, ...),
- a few more source files when the project has few of the above.

At most 40 files, 8 KB each, 90 KB in total, with the same withholding and redaction as a review. Untracked files are not sent. The draft opens in the editor with the list of files that were sent and the warnings of the validator. **Nothing is saved until you click Save.** Read it: a model can state things that are not true.

## Turning documents off

**Send project docs to AI** is on by default and set per repository. Off means reviews send only the changes, and generation reads code and manifests only. The setting lives in GitDeck's own config, not in the repository.

## What the AI tools may do

The prompt holds everything the model is allowed to see. GitDeck starts both command line tools with their tools switched off or locked in:

- **Claude Code**: no tools, `@path` mentions in the text are not expanded into file contents, and reads outside an empty working folder are blocked.
- **Codex**: a permission profile that cannot read the disk outside its empty working folder, your `~/.codex` settings ignored, and MCP servers, apps, plugins and hooks switched off.

A change under review is untrusted text. Without these limits a line in a diff could make a tool read a file from your Mac and send it to the provider. `internal/ai/sandbox_test.go` checks the arguments on every run; `GITDECK_REAL_CLI=1 go test ./internal/ai -run Real` plants a canary file and asks the installed tools for it (this uses your own subscription).

Two consequences: a custom `model_provider` in `~/.codex/config.toml` is not used (only `model` is read), and a Codex release too old to know these options refuses to run instead of running without them. Claude Code still loads your own user settings, including your hooks.
