{
  utils,
  config,
  lib,
  ...
}:
utils.mkAppModule {
  path = "soundsource";
  inherit config;
  imports = [
    (lib.mkRemovedOptionModule ["applications" "soundsource" "package"] "nixpkgs fetches soundsource from the rate-limited Internet Archive; the module installs the soundsource Homebrew cask instead.")
  ];
} (_:
    utils.mkPlatformConfig {
      darwin = {
        homebrew.casks = [
          {
            name = "soundsource";
            greedy = true;
          }
        ];
      };
      nixos = "soundsource is only supported on darwin";
      linux = "soundsource is only supported on darwin";
    })
