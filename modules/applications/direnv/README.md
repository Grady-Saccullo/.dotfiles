# direnv

On by default: [direnv](https://direnv.net) with [nix-direnv](https://github.com/nix-community/nix-direnv),
which caches each project's Nix shell in its `.direnv` directory and registers it as a garbage
collector root, so the shell is not rebuilt on every `cd`.

## Pruning unused shells

Those roots also keep every project's shell in the Nix store for as long as its `.direnv` exists,
including projects you stopped using months ago. With

```nix
applications.direnv.prune.enable = true;
```

a launchd agent runs every Monday at 12:15 and deletes the `.direnv` directory of each nix-direnv
project not loaded for `prune.unusedDays` (30 by default). The next Nix garbage collection then
frees its shell, and direnv builds it again the next time you enter the project.

Projects are found through Nix's garbage collector roots (`/nix/var/nix/gcroots/auto`), so nothing
is searched and only directories named `.direnv` are ever deleted. A project counts as used when a
file directly in its `.direnv`, such as the cached shell that every load reads, was read or changed
within that many days. Each run appends to `~/Library/Logs/direnv-prune.log`.

| Option | Default | What it does |
| --- | --- | --- |
| `prune.enable` | `false` | Turns the schedule on (macOS only). |
| `prune.unusedDays` | `30` | Days without a load before a project's `.direnv` is deleted. |
| `prune.schedule` | Mondays 12:15 | launchd `StartCalendarInterval` entries. |

Tests: `/bin/bash -e tests/direnv-prune.sh`.
