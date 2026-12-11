# `nix fmt` and `nix run .#format`: treefmt with the formatters neovim's conform uses, per file type.
{...}: {
  perSystem = {pkgs, ...}: {
    formatter = pkgs.treefmt.withConfig {
      runtimeInputs = with pkgs; [alejandra biome go prettier ruff shfmt stylua yamlfmt];
      settings = {
        # Run from any repo built on the framework, so the tree is the caller's flake, not this one.
        tree-root-file = "flake.nix";
        on-unmatched = "debug";
        formatter = {
          alejandra = {
            command = "alejandra";
            options = ["--quiet"];
            includes = ["*.nix"];
          };
          biome = {
            command = "biome";
            options = ["format" "--write"];
            includes = ["*.css" "*.js" "*.jsx" "*.json" "*.jsonc" "*.ts" "*.tsx"];
          };
          gofmt = {
            command = "gofmt";
            options = ["-w"];
            includes = ["*.go"];
          };
          prettier = {
            command = "prettier";
            options = ["--write"];
            includes = ["*.html" "*.md"];
          };
          ruff-imports = {
            command = "ruff";
            options = ["check" "--select" "I" "--fix"];
            includes = ["*.py"];
            priority = 0;
          };
          ruff-format = {
            command = "ruff";
            options = ["format"];
            includes = ["*.py"];
            priority = 1;
          };
          shfmt = {
            command = "shfmt";
            options = ["-w"];
            includes = ["*.sh" "*.bash"];
          };
          stylua = {
            command = "stylua";
            includes = ["*.lua"];
          };
          yamlfmt = {
            command = "yamlfmt";
            includes = ["*.yaml" "*.yml"];
          };
        };
      };
    };
  };
}
