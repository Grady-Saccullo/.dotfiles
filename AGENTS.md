# dotfiles

Reusable nix-darwin and home-manager framework. `README.md` explains the design and the module
conventions; read it and the README next to the module you are changing before you edit.

## Rules

- **This repo is public.** Work hostnames, internal tools, vault names and secret values never go
  in it. Real machines and private apps live in a separate flake that imports this one.
- Flakes only see files git tracks: `git add` a new file before evaluating or building.
- App modules use `utils.mkAppModule` and install `cfg.package`, never a hard-coded `pkgs.<name>`.
- Modules never write another app's config. Share values through `ai.*`, `shell.*`, `secrets.*` and
  the other option sets described under "Shared settings" in `README.md`.
- Update the README that covers what you changed in the same commit.

## Commands

```bash
nix run .#test example                  # build the example host and run darwin-rebuild check (sudo)
nix eval --raw .#darwinConfigurations.example.system.drvPath   # evaluate it only, as CI does
/bin/bash -e tests/<name>.sh            # one test file; CI runs every file in tests/ but lib.sh
nix run .#format                        # format every file type
```

`nix run .#switch` changes the running system, so leave it to the user.

Commit subjects follow `type(scope): summary`, as in `feat(ai): ...` or `fix(tests): ...`.
