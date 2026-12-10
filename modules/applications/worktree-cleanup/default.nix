# Removes linked git worktrees whose PR merged, on a launchd schedule. See ./README.md.
{
  utils,
  config,
  lib,
  pkgs,
  ...
}:
utils.mkAppModule {
  path = "worktree-cleanup";
  inherit config;
  extraOptions = {
    roots = lib.mkOption {
      type = lib.types.listOf lib.types.str;
      default = [];
      example = ["~/code"];
      description = ''
        Directories to scan. Each one, and every directory directly in it, that is a git repository
        has its linked worktrees checked, wherever they live. A leading `~` is the user's home.
      '';
    };

    keep = lib.mkOption {
      type = lib.types.listOf lib.types.str;
      default = [".env" ".env.*"];
      example = [".env" ".env.*" "notes"];
      description = ''
        Glob patterns for ignored files and directories that keep a worktree, matched against each
        ignored path in it and that path's name. Untracked and modified files always keep it.
      '';
    };

    schedule = utils.mkScheduleOption [
      {
        Hour = 12;
        Minute = 0;
      }
    ];
  };
} (cfg: let
  tools = [config.applications.git.package config.applications.github-cli.package pkgs.jq];
  script = pkgs.writeShellScriptBin "worktree-cleanup" ''
    export PATH=${lib.makeBinPath tools}:/usr/bin:/bin:/usr/sbin:$PATH
    export WORKTREE_CLEANUP_ROOTS=''${WORKTREE_CLEANUP_ROOTS-${lib.escapeShellArg (lib.concatLines cfg.roots)}}
    export WORKTREE_CLEANUP_KEEP=''${WORKTREE_CLEANUP_KEEP-${lib.escapeShellArg (lib.concatLines cfg.keep)}}
    exec ${pkgs.bash}/bin/bash -e ${./worktree-cleanup.sh} "$@"
  '';
in
  utils.mkPlatformConfig {
    base = lib.mkMerge [
      {
        assertions = [
          {
            assertion = cfg.roots != [];
            message = "applications.worktree-cleanup.roots is empty: list the directories that hold your repositories.";
          }
        ];
      }
      (utils.mkHomeManagerUser {home.packages = [script];})
    ];
    darwin = utils.mkScheduledJob {
      name = "worktree-cleanup";
      command = ["${script}/bin/worktree-cleanup"];
      inherit (cfg) schedule;
    };
    linux = "worktree-cleanup is only supported on darwin";
    nixos = "worktree-cleanup is only supported on darwin";
  })
