# xcode

Installs Xcode from the Mac App Store.

## Scheduled cleanup

Simulator runtimes (8–20 GB each), the simulators made for them, DerivedData and the symbols Xcode
copies from each device you debug on all stay on disk until deleted by hand. With

```nix
applications.xcode.cleanup.enable = true;
```

a launchd agent runs every Monday at 12:45 and:

1. deletes simulator runtimes not used for `cleanup.runtimeDays` (90) days, with
   `xcrun simctl runtime delete --notUsedSinceDays`, which reads Xcode's own record of their use;
2. deletes the simulators whose runtime is gone (`xcrun simctl delete unavailable`);
3. deletes each folder in `~/Library/Developer/Xcode/DerivedData` untouched for
   `cleanup.derivedDataDays` (14) days;
4. deletes each device's folder in `~/Library/Developer/Xcode/*DeviceSupport` untouched for
   `cleanup.deviceSupportDays` (90) days.

A folder is untouched when, two levels deep, nothing in it changed and no file in it was read for
that many days. Xcode rebuilds DerivedData on the next build and copies a device's symbols again
the next time it is connected. Each run appends to `~/Library/Logs/xcode-cleanup.log`.

| Option | Default | What it does |
| --- | --- | --- |
| `cleanup.enable` | `false` | Turns the schedule on. |
| `cleanup.runtimeDays` | `90` | Days without use before a simulator runtime is deleted. |
| `cleanup.derivedDataDays` | `14` | Days untouched before a DerivedData folder is deleted. |
| `cleanup.deviceSupportDays` | `90` | Days untouched before a DeviceSupport folder is deleted. |
| `cleanup.schedule` | Mondays 12:45 | launchd `StartCalendarInterval` entries. |

Tests: `/bin/bash -e tests/xcode-cleanup.sh` (stub `xcrun`).
