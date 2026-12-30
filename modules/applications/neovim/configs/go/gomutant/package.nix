{
  lib,
  buildGoModule,
}:
buildGoModule {
  pname = "gomutant";
  version = "1";
  src = lib.fileset.toSource {
    root = ./.;
    fileset = lib.fileset.difference ./. ./package.nix;
  };
  vendorHash = null;
  meta = {
    description = "Says whether Go tests catch a change to the code, without making the change";
    mainProgram = "gomutant";
  };
}
