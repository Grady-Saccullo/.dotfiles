{
  utils,
  config,
  lib,
  pkgs,
  ...
}:
utils.mkAppModule {
  path = "ripgrep";
  inherit config;
  default = true;
  extraOptions = {
    package = lib.mkPackageOption pkgs "ripgrep" {};
  };
} (cfg:
    lib.mkMerge [
      (utils.mkHomeManagerUser {
        programs.ripgrep = {
          enable = true;
          package = cfg.package;
        };
      })
      {
        ai.tools.rg = {
          purpose = "search file contents; skips hidden, .gitignored and binary files; filter with `-t go` or `-g '*.go'`";
          replaces = "`grep -r`";
          example = "rg -n 'func New' -t go";
        };
      }
    ])
