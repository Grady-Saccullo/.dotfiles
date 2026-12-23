{
  config,
  lib,
  pkgs,
  utils,
  ...
}: let
  testEnabled = config.applications.neovim.test.enable;
  gomutant = pkgs.buildGoModule {
    pname = "gomutant";
    version = "1";
    src = ./gomutant;
    vendorHash = null;
  };
in
  utils.mkNeovimModule {
    inherit config pkgs;
    imports = [./templ.nix];
    path = "go";
    extraConfig = _:
      lib.mkMerge [
        (utils.mkHomeManagerUser {
          home.packages = [pkgs.gopls gomutant];
        })
        {
          ai.lspServers.go = {
            command = "${pkgs.gopls}/bin/gopls";
            args = ["serve"];
            extensionToLanguage = {
              ".go" = "go";
              ".mod" = "go.mod";
              ".sum" = "go.sum";
              ".work" = "go.work";
            };
            description = "go language server for AI tools";
          };

          # By name, not store path: a repo shell's gopls matches its Go, and Claude Code starts a
          # server once when a repo's .mcp.json has the same command.
          ai.mcpServers.gopls = {
            command = "gopls";
            args = ["mcp"];
            alwaysLoad = true;
            description = "Go code intelligence by symbol name";
          };

          ai.tools = {
            gopls = {
              purpose = "Go code by symbol name, as MCP tools loaded from the start: `go_search` finds a symbol, `go_symbol_references` lists its uses with each line, `go_package_api` shows what a package exports, `go_diagnostics` gives the build errors after an edit, and deeper checks for the files you name. They know only the checkout the session started in; in another worktree use `LSP`";
              replaces = "a chain of `rg` and `sed`";
            };
            gomutant = {
              command = "gomutant [go test arguments] <<'EOF'";
              purpose = "prove Go tests cover a line, without writing to the tree. On stdin give the file's path on a line, then a `<<<<<<< SEARCH` / `=======` / `>>>>>>> REPLACE` block for each change to try; blocks need no shell quoting, and a file named once serves the blocks after it. For each change it says caught and by which tests, or survived and which tests reach it. It runs only the tests that reach a change, so give the packages whose tests might, and send every change in one call";
              replaces = "editing the code and restoring it, or an overlay file by hand";
            };
          };
        }
      ];
  } ({
    vimPlugins,
    lazy,
    ...
  }: {
    plugins =
      [
        (vimPlugins.nvim-treesitter.withPlugins (p: [
          p.go
          p.gomod
          p.gosum
          p.gowork
          p.gotmpl
        ]))
      ]
      ++ lazy {
        plugin = vimPlugins.go-nvim;
        ft = ["go" "gomod" "gosum" "gowork" "gotmpl"];
        before = [vimPlugins.guihua-lua];
        # Core inlay hints, diagnostics, conform and the dap module already cover these; go.nvim keeps GoIfErr, gotests, GoAlt, coverage.
        config = builtins.readFile ./go-nvim.lua;
      }
      ++ lib.optionals testEnabled (lazy {
        # nixpkgs lists a bare nvim-treesitter as a dependency; the withPlugins build already provides it.
        plugin = vimPlugins.neotest-golang.overrideAttrs (_: {
          dependencies = [];
          doCheck = false;
        });
        event = ["User HmNeotestAdapters"];
        config = ''
          addNeotestAdapter(function()
            return require("neotest-golang")({ runner = "gotestsum" })
          end)
        '';
      });

    # gopls.go is the toolchain gopls was built with; a repo shell's go still wins on PATH.
    extraPackages =
      [
        pkgs.gopls
        pkgs.gopls.go
      ]
      ++ lib.optional testEnabled pkgs.gotestsum;

    initLua = builtins.readFile ./go-lsp.lua + builtins.readFile ./go-filetype.lua;
  })
