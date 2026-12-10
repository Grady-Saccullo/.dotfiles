# nix-collect-garbage only expires the generations of the user running it, so the root `nix.gc`
# job never touches yours (home-manager, `nix profile`). This runs the same collection as you.
{
  config,
  lib,
  utils,
  ...
}:
lib.mkIf config.nix.gc.automatic (utils.mkScheduledJob {
  name = "nix-gc-user";
  command = [
    "/bin/sh"
    "-c"
    "/bin/wait4path /nix/store && exec ${config.nix.package}/bin/nix-collect-garbage ${config.nix.gc.options}"
  ];
  schedule = config.nix.gc.interval;
})
