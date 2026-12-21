{
  utils,
  config,
  lib,
  pkgs,
  ...
}:
utils.mkAppModule {
  path = "python3";
  inherit config;
  default = true;
  extraOptions = {
    package = lib.mkPackageOption pkgs "python3" {};
  };
} (cfg:
    lib.mkMerge [
      (utils.mkHomeManagerUser {
        # macOS's /usr/bin/python3 is a stub that fails once a Nix dev shell sets DEVELOPER_DIR.
        home.packages = [cfg.package];
      })
      {
        ai.tools.python3.purpose = "run scripts; on PATH from the Nix profile";
      }
    ])
