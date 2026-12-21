{
  utils,
  config,
  lib,
  pkgs,
  ...
}:
utils.mkAppModule {
  path = "brave";
  inherit config;
  imports = [
    (lib.mkRemovedOptionModule ["applications" "brave" "package"] "brave left nixpkgs on 2026-11-03; the module installs the brave-browser Homebrew cask instead.")
  ];
  extraOptions = {
    path = lib.mkOption {
      type = lib.types.str;
      default = "/Applications/Brave Browser.app";
      description = "Path to the Brave Browser application";
    };
    bundleId = lib.mkOption {
      type = lib.types.str;
      default = "com.brave.Browser";
      readOnly = true;
      description = "macOS bundle identifier, for window-manager rules and the like";
    };
  };
} (_: let
  ids =
    [
      # Dark Reader
      "eimadpbcbfnmbkopoojfekhnkhdbieeh"
      # YouTube Dislike
      "gebbhagfogifgggkldgodflihgfeippi"
    ]
    ++ lib.mapAttrsToList (_: e: e.id) (utils.enabled config.browser.extensions.chromium);
  fromWebStore = pkgs.writeText "chrome-web-store-extension.json" (builtins.toJSON {
    external_update_url = "https://clients2.google.com/service/update2/crx";
  });
  # Not Brave's own folder, which macOS guards as its app data (./README.md).
  dir = "/Library/Application Support/Google/Chrome/External Extensions";
in
  utils.mkPlatformConfig {
    darwin = {
      homebrew.casks = [
        {
          name = "brave-browser";
          greedy = true;
        }
      ];
      system.activationScripts.extraActivation.text = ''
        echo >&2 "installing Brave extensions..."
        ${pkgs.bash}/bin/bash -e ${./install-extensions.sh} ${lib.escapeShellArgs ([dir fromWebStore] ++ ids)}
      '';
    };
    nixos = "brave is only supported on darwin: nixpkgs removed the package on 2026-11-03";
    linux = "brave is only supported on darwin: nixpkgs removed the package on 2026-11-03";
  })
