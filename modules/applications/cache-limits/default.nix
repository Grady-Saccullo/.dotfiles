# Empties caches that grow past a size limit, on a launchd schedule. See ./README.md.
{
  utils,
  config,
  lib,
  pkgs,
  ...
}:
utils.mkAppModule {
  path = "cache-limits";
  inherit config;
  extraOptions = {
    caches = lib.mkOption {
      type = lib.types.attrsOf (lib.types.submodule {
        options = {
          path = lib.mkOption {
            type = lib.types.nonEmptyStr;
            description = "The cache directory; its contents are deleted, the directory stays. A leading `~` is the user's home.";
          };
          maxSize = lib.mkOption {
            type = lib.types.ints.positive;
            description = "Size in GB above which the cache is emptied.";
          };
        };
      });
      default = {};
      example = {
        go-build = {
          path = "~/Library/Caches/go-build";
          maxSize = 30;
        };
      };
      description = "Caches to keep under a size limit, by name (used in the log).";
    };

    schedule = utils.mkScheduleOption [
      {
        Hour = 12;
        Minute = 30;
      }
    ];
  };
} (cfg: let
  limits = lib.concatLines (lib.mapAttrsToList (name: c: "${name}\t${toString (c.maxSize * 1048576)}\t${c.path}") cfg.caches);
  script = pkgs.writeShellScript "cache-limits" ''
    export PATH=/usr/bin:/bin:$PATH
    export CACHE_LIMITS=${lib.escapeShellArg limits}
    exec ${pkgs.bash}/bin/bash -e ${./cache-limits.sh}
  '';
in
  utils.mkPlatformConfig {
    base.assertions = [
      {
        assertion = cfg.caches != {};
        message = "applications.cache-limits.caches is empty: name the caches to keep under a limit.";
      }
    ];
    darwin = utils.mkScheduledJob {
      name = "cache-limits";
      command = ["${script}"];
      inherit (cfg) schedule;
    };
    linux = "cache-limits is only supported on darwin";
    nixos = "cache-limits is only supported on darwin";
  })
