# OpenAI's Codex CLI, fed from the `ai.*` bus. See ../../ai/README.md.
{
  utils,
  config,
  lib,
  pkgs,
  ...
}: let
  ai = config.ai;
  aiLib = import ../../ai/lib.nix {inherit lib pkgs utils ai;};
  tomlFormat = pkgs.formats.toml {};
in
  utils.mkAppModule {
    path = "codex";
    inherit config;
    extraOptions = {
      package = lib.mkPackageOption pkgs "codex" {};

      settings = lib.mkOption {
        inherit (tomlFormat) type;
        default = {};
        description = ''
          Merged into ~/.codex/config.toml on every switch, over what is there. Codex keeps the file
          writable, so a key removed here stays in it until deleted by hand.
        '';
      };

      plugins = lib.mkOption {
        type = lib.types.attrsOf (lib.types.either lib.types.package lib.types.path);
        default = {};
        description = "Plugin directories by the name in their `.codex-plugin/plugin.json`.";
      };
    };
  } (cfg: let
    decisions = {
      allow = "allow";
      ask = "prompt";
      deny = "forbidden";
    };
    rules = lib.concatStrings (lib.concatLists (lib.mapAttrsToList (kind: decision:
        map (words: "prefix_rule(pattern = ${builtins.toJSON words}, decision = \"${decision}\")\n")
        (aiLib.commandPrefixes kind))
      decisions));

    hooks =
      aiLib.hooksByEvent [
        "SessionStart"
        "SessionEnd"
        "UserPromptSubmit"
        "PreToolUse"
        "PermissionRequest"
        "PostToolUse"
        "PreCompact"
        "PostCompact"
        "SubagentStart"
        "SubagentStop"
        "Stop"
      ] (name: h:
        lib.optionalAttrs (h.matcher != null) {inherit (h) matcher;}
        // {
          hooks = [
            ({
                type = "command";
                command = aiLib.hookCommand "codex" name h;
              }
              // lib.optionalAttrs (h.timeout != null) {inherit (h) timeout;})
          ];
        });

    # home-manager's `enableMcpIntegration` also passes on Claude Code's `alwaysLoad`, which Codex warns about.
    mcpServer = hmLib: name: server:
      hmLib.hm.mcp.transformMcpServer {
        inherit server;
        exclude = ["alwaysLoad" "headers" "type"];
        extraTransforms = [
          (s: s // {http_headers = s.headers or {};})
          (hmLib.hm.mcp.wrapEnvFilesCommand {inherit pkgs name;})
          # The settings type takes a string, not the wrapper's derivation.
          (s: s // lib.optionalAttrs ((s.command or null) != null) {command = "${s.command}";})
        ];
      };

    # Codex skips a user's own hooks until each is approved in `/hooks`; these count as managed policy.
    requirements = lib.mkIf (hooks != {}) {
      environment.etc."codex/requirements.toml".source = tomlFormat.generate "codex-requirements.toml" {
        features.hooks = true;
        hooks = hooks // {managed_dir = "${pkgs.local.hook-adapter}";};
      };
    };
  in
    lib.mkMerge [
      {
        applications.codex.settings = lib.mapAttrs (_: lib.mkDefault) {
          approval_policy = "on-request";
          approvals_reviewer = "auto_review";
          sandbox_mode = "workspace-write";
          check_for_update_on_startup = false;
          # Repos without an AGENTS.md often have a CLAUDE.md.
          project_doc_fallback_filenames = ["CLAUDE.md"];
          # The limit covers the global file too, and the default 32 KiB cuts off a repo's own.
          project_doc_max_bytes = 65536;
        };
      }
      (utils.mkPlatformConfig {
        base = utils.mkHomeManagerUser ({
          config,
          lib,
          ...
        }: {
          programs.codex = {
            enable = true;
            inherit (cfg) package;
            settings = lib.mkMerge [
              cfg.settings
              (lib.mkIf config.programs.mcp.enable {
                mcp_servers = lib.mapAttrs (mcpServer lib) config.programs.mcp.servers;
              })
            ];
            # home-manager names a plugin after its `pname`, and Codex looks it up by its manifest's name.
            plugins =
              lib.mapAttrsToList (name: plugin:
                if lib.isDerivation plugin
                then plugin // {pname = name;}
                else plugin)
              cfg.plugins;
            mutableSettings = true;
            skills = aiLib.contentOf ai.skills;
            rules = lib.optionalAttrs (rules != "") {ai = rules;};
          };
          home.file = aiLib.instructionsAt ".codex/AGENTS.md";
        });
        darwin = requirements;
        nixos = requirements;
        # No root here to write /etc/codex, so these wait for approval in `/hooks`.
        linux = utils.mkHomeManagerUser {programs.codex = {inherit hooks;};};
      })
    ])
