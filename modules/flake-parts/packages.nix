# `nix build .#<pname>` for every package.nix under modules/ (overlays/local.nix).
{...}: {
  perSystem = {pkgs, ...}: {packages = pkgs.local;};
}
