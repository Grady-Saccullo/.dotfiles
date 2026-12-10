# docker

Installs the Docker CLI with [colima](https://github.com/abiosoft/colima) as the VM that runs the
daemon on macOS, and the daemon itself on NixOS.

## Scheduled prune

Images, stopped containers and build cache pile up inside the colima VM, and its disk file on macOS
only shrinks when the VM trims it. With

```nix
applications.docker.prune.enable = true;
```

a launchd agent runs every Monday at noon and, in each colima VM that is running, removes:

- stopped containers, unused images (`--all`), unused networks and build cache older than
  `prune.olderThan` (`168h` by default, Docker's `until` filter);
- then runs `fstrim` in the VM, so the freed blocks are returned to macOS.

Volumes are never pruned: they hold the data of local databases and other services. A VM that is not
running is skipped, which is why it runs at noon on a weekday rather than at night. Each run appends
to `~/Library/Logs/docker-prune.log`.

| Option | Default | What it does |
| --- | --- | --- |
| `prune.enable` | `false` | Turns the schedule on (macOS only). |
| `prune.olderThan` | `"168h"` | Only objects older than this are removed. |
| `prune.schedule` | Mondays 12:00 | launchd `StartCalendarInterval` entries. |

Tests: `/bin/bash -e tests/docker-prune.sh` (stub `colima`).
