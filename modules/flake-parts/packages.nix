# Programs this repo owns, built by the recipe the modules use: `nix build .#<name>`.
{...}: {
  perSystem = {pkgs, ...}: {
    packages = {
      gomutant = pkgs.callPackage ../applications/neovim/configs/go/gomutant/package.nix {};
      hook-adapter = pkgs.callPackage ../ai/hook-adapter/package.nix {};
    };
  };
}
