---
name: sona
description: Read SonarQube issues and Quality Gate status with the `sona` CLI, and fix those issues in the current repo. Use when the user mentions SonarQube or Sonar issues, a failing quality gate, code smells to fix, or runs `sona`.
---

# sona

`sona` is a single binary that reads open issues and the Quality Gate from a SonarQube Community server. `sona -h` and `sona <command> -h` are the source of truth for commands and flags; read them before using a flag you have not seen work.

## Setup check

1. `sona version` runs. If not found, point the user to the release page of `Fong-fong/sonarqube-view` and stop.
2. `SONAR_HOST_URL` and `SONAR_TOKEN` are set. Ask the user for them; never print the token or write it to a file.
3. The project is known: `SONAR_PROJECT_KEY` is set, or `.scannerwork/report-task.txt` exists in the working directory. Otherwise list the projects the token can see:

   ```bash
   curl -s -u "$SONAR_TOKEN:" "$SONAR_HOST_URL/api/components/search?qualifiers=TRK&ps=500" | jq -r '.components[] | "\(.key)\t\(.name)"'
   ```

   Pick the keys that match the current repo's directory name or git remote, and ask the user to choose one (show the whole list when nothing matches). Pass the choice inline for this session, `SONAR_PROJECT_KEY=<key> sona list`, and leave the user's environment unchanged.

Done when `sona list | head -1` prints an issue or nothing, with exit 0.

## Pick the command

| Goal | Command |
|---|---|
| Count or filter issues | `sona list` (TSV: severity, type, `path:line`, rule, message) or `sona list -json` with `jq` |
| Fix issues in this repo | the fix loop below |
| CI report and gate check | `sona ci` (exit 1 when the gate is `ERROR`) |
| Browse interactively | tell the user to run `sona tui` or `sona web` themselves; both are interactive and block the shell |

Exit codes: `0` ok, `1` error or failed gate, `2` bad usage, `130` interrupted. Status goes to stderr, data to stdout.

## Fix loop

Run from the directory SonarQube scanned (the repo root, or the folder set as `sonar.projectBaseDir`): every `path` is relative to it.

1. `sona export` writes `sonar-issues.md`: one `- [ ]` line per issue, grouped by file, with `path:line`, severity, type, rule and a link.
2. Work file by file, highest severity first (BLOCKER, CRITICAL, MAJOR, MINOR, INFO). For each issue: read the code at `path:line`, fix the cause the rule names, then tick its box (`- [x]`). When a fix would change behaviour or the rule looks like a false positive, leave the box open and note why on that line.
3. Run the repo's own tests and linters after each file.

Done when every box is ticked or carries a note, and the tests pass. SonarQube only sees the fixes after the next scan, so `sona list` still shows them until the user rescans.

`sonar-issues.md` is a working file; keep it out of commits.
