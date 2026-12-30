# Programs this repo owns, built by the recipe the modules use: `nix build .#<name>`.
{...}: {
  perSystem = {pkgs, ...}: {
    packages.hook-adapter = pkgs.callPackage ../ai/hook-adapter/package.nix {};
  };
}
