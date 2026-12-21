{
  utils,
  config,
  lib,
  inputs,
  ...
}:
utils.mkAppModule {
  path = "nix";
  inherit config;
  default = true;
} (_:
    lib.mkMerge [
      (utils.mkHomeManagerUser {
        # The user registry shadows the system one. A `nix registry pin` there names a store path
        # that garbage collection later deletes; this entry follows the lock and keeps it alive.
        nix.registry.nixpkgs.flake = inputs.nixpkgs-unstable;
      })
      {
        ai.tools = {
          nix-shell = {
            command = "nix shell nixpkgs#<pkg> -c <command>";
            purpose = "run a tool that is not installed";
          };
          coreutils.purpose = "GNU inside Nix dev shells, as is `sed`, so write `stat -c %s`, not BSD `stat -f %z`";
        };
      }
    ])
