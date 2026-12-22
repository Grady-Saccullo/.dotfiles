{
  utils,
  config,
  lib,
  pkgs,
  ...
}:
utils.mkAppModule {
  path = "ast-grep";
  inherit config;
  default = true;
  extraOptions = {
    package = lib.mkPackageOption pkgs "ast-grep" {};
  };
} (cfg:
    lib.mkMerge [
      (utils.mkHomeManagerUser {
        home.packages = [cfg.package];
      })
      {
        ai.tools.ast-grep = {
          purpose = "find code by its shape, across line breaks, and rewrite every match (`-r '<new>' -U`); `$X` stands for any expression, `$$$` for any number of them; `-l` takes go, ts, python, bash, nix and more";
          replaces = "a regex over code, or the same edit made by hand in many files";
          example = "ast-grep run -l go -p 'if err != nil { return err }' internal";
        };
      }
    ])
