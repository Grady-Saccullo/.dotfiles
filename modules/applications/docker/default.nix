{
  utils,
  config,
  lib,
  pkgs,
  ...
}:
utils.mkAppModule {
  path = "docker";
  inherit config;
  extraOptions = {
    package = lib.mkPackageOption pkgs "docker" {};

    prune = {
      enable = lib.mkEnableOption "a scheduled prune of every running colima VM (see ./README.md)";

      olderThan = lib.mkOption {
        type = lib.types.str;
        default = "168h";
        description = "Docker's `until` filter: only objects older than this Go duration are pruned.";
      };

      # On a weekday at noon, when colima is most likely running; a stopped VM is skipped.
      schedule = utils.mkScheduleOption [
        {
          Weekday = 1;
          Hour = 12;
          Minute = 0;
        }
      ];
    };
  };
} (cfg: let
  prune = pkgs.writeShellScript "docker-prune" ''
    export PATH=${lib.makeBinPath [pkgs.colima pkgs.jq]}:/usr/bin:/bin:$PATH
    exec ${pkgs.bash}/bin/bash -e ${./prune.sh} "$@"
  '';
in
  utils.mkPlatformConfig {
    darwin = lib.mkMerge [
      (utils.mkHomeManagerUser {
        home.packages = [
          pkgs.colima
          cfg.package
          pkgs.docker-buildx
        ];
      })
      (lib.mkIf cfg.prune.enable (utils.mkScheduledJob {
        name = "docker-prune";
        command = ["${prune}" cfg.prune.olderThan];
        inherit (cfg.prune) schedule;
      }))
    ];
    nixos = {
      virtualisation.docker.enable = true;
      virtualisation.docker.package = cfg.package;
    };
    linux = utils.mkHomeManagerUser {
      home.packages = [cfg.package];
    };
  })
