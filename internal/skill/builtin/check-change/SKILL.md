---
name: check-change
description: Find documentation, code comments, user-facing strings and test descriptions that a change made false or misleading, each with code evidence. Use when asked to check a diff, commit, branch or pull request for stale or wrong text, and before finishing a change that alters behavior when the project's instructions ask for this check.
---

# Check a change for text it made false

A change that alters behavior can leave text elsewhere describing the old
behavior, or write new text that is wrong. Later maintainers, people and models
alike, trust that text and build on it. Find such text, with evidence, and
correct or report it.

## Scope

- By default, check the uncommitted change: `git diff HEAD` and new files from
  `git status`. When the request names a commit, range, branch or pull request,
  check that instead (`git show <commit>`, `git diff <base>...<head>`).
- The subject is the behavior the change alters: functions, settings, commands,
  flags, defaults, error codes, messages, file formats.
- A documentation-only change is in scope; its new text can itself be wrong.

## What counts as a finding

Report text only when both hold:

1. It relates to the change: the change wrote or edited it, or it describes
   behavior, code, settings, commands or errors the change altered. Search the
   whole repository for such text (other guides, READMEs, code and doc
   comments, user-facing strings, test names and comments), not only the files
   in the diff.
2. Under the code after the change, it is false, or likely to lead a later
   maintainer to write wrong code.

Do not report style, problems unrelated to the change, or missing
documentation. Zero findings is a valid result; precision matters more than
recall.

## Check independently

The author of a change, and anyone who has read the author's account of it,
tends to read text the way the change intended. Delegate the search before
investigating the change yourself: give an `explore` subagent only the scope
(how to obtain the diff), the criteria above and the finding format. Leave out
your summary of the change, suspected findings and files to check; the
subagent should form its own view from the diff and the code. Split a change
that spans unrelated areas across parallel subagents by path. Without a
subagent, check the text against the code yourself, reading the relevant code
paths fully.

Then verify every reported finding against the code before relying on it, and
drop any that do not hold.

## Each finding

- `location`: `path:line` of the text
- `quote`: the text
- `evidence`: `path:line` and a short code quote showing the actual behavior
- `kind`: `written_wrong` when the change wrote the text, `left_stale` when the
  change altered what the text describes
- `confidence`: 0 to 1
- `fix`: one sentence

## Afterwards

- If you made the change in this conversation, correct the findings as part of
  the same change and list what you corrected.
- If a person made the change, report the findings and ask before editing.
- If the evidence leaves a choice between fixing the code and fixing the text,
  say so and ask; do not rewrite a stated contract to match the code.
