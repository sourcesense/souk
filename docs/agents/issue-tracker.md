# Issue tracker: GitHub Issues

Issues for this repo live in GitHub Issues at `github.com/sourcesense/souk`. Use the `gh` CLI for every operation. Specs live in the repo as `.scratch/<feature-slug>/spec.md`.

## Conventions

- **Repo**: `gh` infers it from `git remote -v` inside a clone. Before the first `gh issue create` of a session, check the target with `gh repo view --json nameWithOwner`; it must be `sourcesense/souk`. Otherwise pass `--repo sourcesense/souk`.
- **Create an issue**: `gh issue create --title "..." --label "..." --body-file - <<'EOF' ... EOF` (heredoc for multi-line bodies).
- **Read an issue**: `gh issue view <n> --json number,title,body,state,labels,comments`.
- **List issues**: `gh issue list --state open --limit 500 --json number,title,state,labels,body --jq '[.[] | {number, title, state, labels: [.labels[].name], body}]'`, narrowed with `--label` and `--state`.
- **Triage state**: a label from `triage-labels.md`. An issue carries one triage label at a time: swap with `gh issue edit <n> --remove-label "<old>" --add-label "<new>"`.
- **Comment**: `gh issue comment <n> --body "..."`.
- **Close**: post the explanation with `gh issue comment <n> --body "..."`, then `gh issue close <n>`. On an already-closed issue, `gh issue close --comment` drops the comment and still exits 0.
- **Sub-issue**: `gh issue create --parent <parent> ...`, or `gh issue edit <parent> --add-sub-issue <child>` (`gh` 2.94+). Older `gh`: `gh api --method POST repos/sourcesense/souk/issues/<parent>/sub_issues -F sub_issue_id=<child-db-id>`.
- **Blocking**: GitHub native issue dependencies. Add an edge with `gh issue create --blocked-by <n>,<n> ...` or `gh issue edit <child> --add-blocked-by <blocker>` (`gh` 2.94+). Older `gh`: `gh api --method POST repos/sourcesense/souk/issues/<child>/dependencies/blocked_by -F issue_id=<blocker-db-id>`, where `<blocker-db-id>` is the numeric database id from `gh api repos/sourcesense/souk/issues/<n> --jq .id` (not the `#number` or `node_id`). Every edge is also written as a `Blocked by: #<n>, #<n>` line near the top of the child body, so `gh issue list` output carries it. A ticket is unblocked when every blocker is closed.
- **Read blockers**: `gh issue view <n> --json blockedBy --jq '[.blockedBy.nodes[] | {number, state}]'`. Open blockers only: `gh api repos/sourcesense/souk/issues/<n> --jq .issue_dependencies_summary.blocked_by` (0 means startable).

## Pull requests as a triage surface

**PRs as a request surface: no.** _(`/triage` reads this flag.)_

Issues and PRs share one number space: resolve a bare `#42` with `gh issue view 42`, falling back to `gh pr view 42`.

## When a skill says "publish to the issue tracker"

Create a GitHub issue as in **Create an issue**, with a triage label.

## When a skill says "fetch the relevant ticket"

Read it as in **Read an issue**. The user normally passes the issue number or URL.

## Wayfinding operations

Used by `/wayfinder`. The **map** is one issue with **child** issues as tickets.

- **Map**: an issue labelled `wayfinder:map` holding the Notes / Decisions-so-far / Fog body: `gh issue create --label wayfinder:map ...`.
- **Child ticket**: a sub-issue of the map (see **Sub-issue**), labelled `wayfinder:<type>` (`research`/`prototype`/`grilling`/`task`), with the question in the body.
- **Blocking**: see **Blocking** under Conventions.
- **Frontier**: the map's open sub-issues with no open blocker and no assignee; first in map order wins.
- **Claim**: `gh issue edit <n> --add-assignee @me`, the session's first write.
- **Resolve**: `gh issue comment <n> --body "<answer>"`, then `gh issue close <n>`, then append a context pointer (gist + link) to the map's Decisions-so-far.

## dark-factory operations

The ticket id is the issue number. The `spec` field is a `Spec: <path>` line (the spec's repo path) as the first line of the issue body, followed by a `Blocked by: #<n>, #<n>` line when the ticket has blockers.

- **create**: `gh issue create --title "<title>" --label ready-for-agent --body-file - <<'EOF' ... EOF` with a body in the `to-tickets` template, starting with the `Spec:` line and, for a ticket with blockers, the `Blocked by:` line. Then add each blocking edge as in **Blocking**. The new issue number is the last path segment of the URL `gh` prints.
- **set_status**: one status label at a time.
  - open: `gh issue reopen <n>` if closed, then `gh issue edit <n> --remove-label blocked --add-label ready-for-agent`.
  - done: `gh issue edit <n> --remove-label ready-for-agent --remove-label blocked`, then `gh issue close <n> --reason completed`.
  - blocked: `gh issue edit <n> --remove-label ready-for-agent --add-label blocked`, then the reason with `gh issue comment <n> --body "..."`.
- **list**: `gh issue list --state all --limit 1000 --json number,title,state,labels,body,url --jq '[.[] | {id: .number, title, ref: .url, state, labels: [.labels[].name], body}]'`, keeping issues whose body starts with a `Spec:` line. Status: closed is done; open with label `blocked` is blocked; any other open issue is open. `spec` is the `Spec:` line's path, `blocked_by` the issue numbers on the `Blocked by:` line.
