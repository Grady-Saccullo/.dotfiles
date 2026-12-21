{
  inputs,
  lib,
  utils,
  ...
}: let
  inherit (inputs) self;
in {
  imports = [
    (inputs.home-manager.darwinModules.home-manager)
  ];

  config = lib.mkMerge [
    {
      home-manager.useGlobalPkgs = true;
      home-manager.useUserPackages = true;
      # Without it, the first switch that manages a file already on disk fails instead of keeping a copy.
      home-manager.backupFileExtension = "backup";
    }
    (utils.mkHomeManagerUser {
      home.stateVersion = self.constants.stateVersion;

      xdg.enable = true;
    })
  ];
}
