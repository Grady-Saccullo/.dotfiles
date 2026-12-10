# cache-limits

Keeps caches that only ever grow (Go's build and module caches, npm, yarn, uv, ...) under a size
limit. A launchd agent checks each one every day at 12:30 and empties it when it is over its limit.
Emptying only when over a limit, instead of on every run, means a cache that stays small is never
thrown away, and you only pay for one slow build or download after a big one is cleared.

```nix
applications.cache-limits = {
  enable = true;
  caches = {
    go-build = {
      path = "~/Library/Caches/go-build";
      maxSize = 30; # GB
    };
    go-modules = {
      path = "~/go/pkg/mod";
      maxSize = 30;
    };
  };
};
```

Only list caches the tool rebuilds by itself. The contents of `path` are deleted and the directory
itself is kept; files a tool made read-only (Go's module cache) are made writable first. A path that
is missing, a symlink, `/` or your home directory is skipped. A tool in the middle of a build when
its cache is emptied may fail that once.

Each run logs every cache's size to `~/Library/Logs/cache-limits.log`.

| Option | Default | What it does |
| --- | --- | --- |
| `caches.<name>.path` | | The cache directory. A leading `~` is your home. |
| `caches.<name>.maxSize` | | Limit in GB. |
| `schedule` | daily 12:30 | launchd `StartCalendarInterval` entries. |

macOS only: the schedule is a launchd agent. Tests: `/bin/bash -e tests/cache-limits.sh`.
