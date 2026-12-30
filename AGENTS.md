# dotfiles

Read `README.md`, and the README next to the module you are changing, before you edit.

- This repo is public: nothing about work, real machines or secrets goes in it.
- Flakes only see files git tracks, so `git add` a new file before evaluating.
- `nix eval --raw .#darwinConfigurations.example.system.drvPath` checks the example host without building.
- `nix run .#switch` changes the running system: leave it to the user.
- Commit subjects follow `type(scope): summary`.
