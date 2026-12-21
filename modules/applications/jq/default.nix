{
  utils,
  config,
  lib,
  pkgs,
  ...
}:
utils.mkAppModule {
  path = "jq";
  inherit config;
  default = true;
  extraOptions = {
    package = lib.mkPackageOption pkgs "jq" {};
  };
} (cfg:
    lib.mkMerge [
      (utils.mkHomeManagerUser {
        programs.jq = {
          enable = true;
          package = cfg.package;
        };
      })
      {
        ai.tools.jq = {
          purpose = "read or reshape JSON";
          example = "jq -r '.items[].name' out.json";
        };
      }
    ])
