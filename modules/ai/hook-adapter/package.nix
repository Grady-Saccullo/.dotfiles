{
  lib,
  buildGoModule,
}:
buildGoModule {
  pname = "hook-adapter";
  version = "1";
  src = lib.fileset.toSource {
    root = ./.;
    fileset = lib.fileset.difference ./. ./package.nix;
  };
  vendorHash = null;
  meta = {
    description = "Runs hooks written for Claude Code in Codex and Antigravity";
    mainProgram = "hook-adapter";
  };
}
