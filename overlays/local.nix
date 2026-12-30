# `pkgs.local.<pname>`: every package.nix under modules/. A namespace, so none can shadow a nixpkgs
# package, and so the names can come from the packages without evaluating `pkgs` in a loop.
final: _: let
  inherit (final) lib;
  recipes = lib.filter (path: baseNameOf path == "package.nix") (lib.filesystem.listFilesRecursive ../modules);
  named = path: let
    package = final.callPackage path {};
  in {${package.pname} = package;};
  # A name used twice is an error, rather than one package silently winning.
  unique = name: packages:
    if lib.length packages == 1
    then lib.head packages
    else throw "pkgs.local.${name}: more than one package.nix has this pname";
in {
  local = lib.zipAttrsWith unique (map named recipes);
}
