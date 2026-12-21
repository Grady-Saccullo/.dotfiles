{
  utils,
  config,
  lib,
  pkgs,
  ...
}:
utils.mkAppModule {
  path = "nodejs";
  inherit config;
  default = true;
  extraOptions = {
    package = lib.mkPackageOption pkgs "nodejs" {};
  };
} (cfg:
    lib.mkMerge [
      (utils.mkHomeManagerUser {
        # Agents and plugins run `node` by name outside any project's dev shell.
        home.packages = [cfg.package];
      })
      {
        ai.tools.node.purpose = "run JavaScript; on PATH from the Nix profile";
      }
    ])
