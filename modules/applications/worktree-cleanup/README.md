# worktree-cleanup

Removes the git worktrees you no longer need once their pull request has merged, on a schedule.
Worktrees pile up (one per branch, each with its own `node_modules` or build output), and a merged
PR is the point where one stops being useful.

```nix
applications.worktree-cleanup = {
  enable = true;
  roots = ["~/code"];
};
```

This installs `worktree-cleanup` and a launchd agent that runs it every day at noon (change it with
`schedule`). Each run appends to `~/Library/Logs/worktree-cleanup.log`.

## What it removes

Every git repository in a root (the root itself and each directory directly in it) has its linked
worktrees checked, wherever they live on disk. The repository's own checkout is never touched. A
worktree is removed with `git worktree remove` when all of these hold:

- its branch has a merged PR on GitHub (looked up with `gh pr list --head <branch>`) and no open one;
- its `HEAD` is that PR's head commit or an ancestor of it, so every commit in it is on GitHub. When
  the PR's head was never fetched locally, GitHub's compare API answers instead;
- `git status` shows no modified or untracked files;
- no ignored file or directory matches a `keep` pattern (`.env` and `.env.*` by default). Other
  ignored files, such as `node_modules` or build output, go with the worktree;
- no running process has its working directory inside it.

Detached, locked and missing worktrees, jj workspaces (a `.jj` directory) and branches without a
merged PR are skipped without a message. Merged worktrees it keeps are logged with the reason, as is
a `gh` failure.

Branches are kept, so `git worktree add <path> <branch>` brings one back.

## Running it yourself

```bash
worktree-cleanup --dry-run           # what the next run would remove, from the configured roots
worktree-cleanup ~/src ~/work        # other roots, just this once
```

`gh` must be logged in (`gh auth login`). The agent runs as you, so it uses the same login.

## Options

| Option | Default | What it does |
| --- | --- | --- |
| `roots` | `[]` (required) | Directories to scan. |
| `keep` | `[".env" ".env.*"]` | Glob patterns for ignored paths that keep a worktree, matched against the path and its name. |
| `schedule` | `[{Hour = 12; Minute = 0;}]` | launchd `StartCalendarInterval` entries. |

macOS only: the schedule is a launchd agent.

## Tests

`/bin/bash -e tests/worktree-cleanup.sh` runs the script on throwaway repositories with a stub `gh`
and `lsof`.
