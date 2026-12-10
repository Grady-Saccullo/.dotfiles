{
  utils,
  config,
  lib,
  pkgs,
  ...
}:
utils.mkAppModule {
  path = "xcode";
  inherit config;
  extraOptions = {
    bundleId = lib.mkOption {
      type = lib.types.str;
      default = "com.apple.dt.Xcode";
      readOnly = true;
      description = "macOS bundle identifier, for window-manager rules and the like";
    };

    cleanup = {
      enable = lib.mkEnableOption "deleting unused simulators, DerivedData and DeviceSupport on a schedule (see ./README.md)";

      runtimeDays = lib.mkOption {
        type = lib.types.ints.positive;
        default = 90;
        description = "Simulator runtimes not used for this many days are deleted, with their simulators.";
      };

      derivedDataDays = lib.mkOption {
        type = lib.types.ints.positive;
        default = 14;
        description = "DerivedData folders untouched for this many days are deleted.";
      };

      deviceSupportDays = lib.mkOption {
        type = lib.types.ints.positive;
        default = 90;
        description = "DeviceSupport folders (device symbols) untouched for this many days are deleted.";
      };

      schedule = utils.mkScheduleOption [
        {
          Weekday = 1;
          Hour = 12;
          Minute = 45;
        }
      ];
    };
  };
} (cfg: let
  cleanup = pkgs.writeShellScript "xcode-cleanup" ''
    export PATH=/usr/bin:/bin:$PATH
    exec ${pkgs.bash}/bin/bash -e ${./cleanup.sh} "$@"
  '';
in
  utils.mkPlatformConfig {
    darwin = lib.mkMerge [
      {
        homebrew.masApps = {
          "Xcode" = 497799835;
        };
      }
      (lib.mkIf cfg.cleanup.enable (utils.mkScheduledJob {
        name = "xcode-cleanup";
        command = ["${cleanup}"] ++ map toString [cfg.cleanup.runtimeDays cfg.cleanup.derivedDataDays cfg.cleanup.deviceSupportDays];
        inherit (cfg.cleanup) schedule;
      }))
    ];
    nixos = "xcode is only supported on darwin";
    linux = "xcode is only supported on darwin";
  })
