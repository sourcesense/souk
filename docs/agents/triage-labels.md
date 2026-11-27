# Triage Labels

The skills speak in terms of five canonical triage roles. This file maps those roles to the GitHub labels of `github.com/sourcesense/souk`.

| Label in mattpocock/skills | GitHub label      | Meaning                                  |
| -------------------------- | ----------------- | ---------------------------------------- |
| `needs-triage`             | `needs-triage`    | Maintainer needs to evaluate this issue  |
| `needs-info`               | `needs-info`      | Waiting on reporter for more information |
| `ready-for-agent`          | `ready-for-agent` | Fully specified, ready for an AFK agent  |
| `ready-for-human`          | `ready-for-human` | Requires human implementation            |
| `wontfix`                  | `wontfix`         | Will not be actioned                     |

dark-factory adds one status label:

| Status    | GitHub label | Meaning                                   |
| --------- | ------------ | ----------------------------------------- |
| `blocked` | `blocked`    | An agent run stopped on this ticket       |

When a skill mentions a role (e.g. "apply the AFK-ready triage label"), apply the corresponding GitHub label with `gh issue edit <n> --add-label "<label>"`.

The labels exist in the repo before first use. Create or update them with:

```sh
gh label create needs-triage    --repo sourcesense/souk --color FBCA04 --force --description "Maintainer needs to evaluate this issue"
gh label create needs-info      --repo sourcesense/souk --color D4C5F9 --force --description "Waiting on reporter for more information"
gh label create ready-for-agent --repo sourcesense/souk --color 0E8A16 --force --description "Fully specified, ready for an AFK agent"
gh label create ready-for-human --repo sourcesense/souk --color 1D76DB --force --description "Requires human implementation"
gh label create wontfix         --repo sourcesense/souk --color FFFFFF --force --description "Will not be actioned"
gh label create blocked         --repo sourcesense/souk --color B60205 --force --description "An agent run stopped on this ticket"
```
