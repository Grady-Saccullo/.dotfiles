{
  utils,
  config,
  lib,
  pkgs,
  ...
}:
utils.mkAppModule {
  path = "direnv";
  inherit config;
  default = true;
  extraOptions = {
    package = lib.mkPackageOption pkgs "direnv" {};

    prune = {
      enable = lib.mkEnableOption "deleting the cached shells of projects not loaded for `prune.unusedDays`, on a schedule (see ./README.md)";

      unusedDays = lib.mkOption {
        type = lib.types.ints.positive;
        default = 30;
        description = "A project's `.direnv` is deleted when it was not loaded for this many days.";
      };

      schedule = utils.mkScheduleOption [
        {
          Weekday = 1;
          Hour = 12;
          Minute = 15;
        }
      ];
    };
  };
} (cfg: let
  prune = pkgs.writeShellScript "direnv-prune" ''
    export PATH=/usr/bin:/bin:$PATH
    exec ${pkgs.bash}/bin/bash -e ${./prune.sh} "$@"
  '';
in
  lib.mkMerge [
    (utils.mkHomeManagerUser {
      programs.direnv = {
        enable = true;
        package = cfg.package;
        enableZshIntegration = config.applications.zsh.enable;
        nix-direnv.enable = true;
        # Suppress the noisy `direnv: export +VAR +VAR ...` env-diff dump on
        # every shell entry. Keeps the concise `direnv: loading` status line.
        config.global.hide_env_diff = true;
      };
    })
    (lib.mkIf cfg.prune.enable (utils.mkPlatformConfig {
      darwin = utils.mkScheduledJob {
        name = "direnv-prune";
        command = ["${prune}" (toString cfg.prune.unusedDays)];
        inherit (cfg.prune) schedule;
      };
      linux = "direnv.prune is only supported on darwin";
      nixos = "direnv.prune is only supported on darwin";
    }))
  ])
