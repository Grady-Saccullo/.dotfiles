# Google's Antigravity CLI (`agy`), fed from the `ai.*` bus. See ./README.md for what maps where.
{
  utils,
  config,
  lib,
  pkgs,
  ...
}: let
  ai = config.ai;
  aiLib = import ../../ai/lib.nix {inherit lib pkgs utils ai;};
  jsonFormat = pkgs.formats.json {};

  # Both generations of its tool names, since the CLI's own docs disagree on which hooks see.
  toolNames = {
    Bash = ["run_command"];
    Read = ["read_file"];
    Write = ["write_file" "write_to_file"];
    Edit = ["edit_file" "replace_file_content" "multi_replace_file_content"];
    MultiEdit = ["multi_replace_file_content"];
  };
  matcherFor = matcher:
    lib.concatStringsSep "|" (lib.unique
      (lib.concatMap (name: toolNames.${name} or [name]) (lib.splitString "|" matcher)));
in
  utils.mkAppModule {
    path = "antigravity-cli";
    inherit config;
    extraOptions = {
      package = lib.mkPackageOption pkgs "antigravity-cli" {};

      settings = lib.mkOption {
        inherit (jsonFormat) type;
        default = {};
        description = ''
          Merged into ~/.gemini/antigravity-cli/settings.json on every switch, over what is there.
          The CLI keeps the file writable, so a key removed here stays in it until deleted by hand.
        '';
      };

      plugins = lib.mkOption {
        type = lib.types.attrsOf (lib.types.either lib.types.package lib.types.path);
        default = {};
        description = "Plugin directories by name, each with a `plugin.json` or `.antigravity-plugin/plugin.json`.";
      };
    };
  } (cfg: let
    tools = aiLib.toolsRule {};

    permissions =
      lib.filterAttrs (_: rules: rules != []) (lib.genAttrs ["allow" "ask" "deny"] (kind:
          map (words: "command(${lib.concatStringsSep " " words})") (aiLib.commandPrefixes kind)));

    handler = name: h:
      {
        type = "command";
        command = aiLib.hookCommand "antigravity" name h;
      }
      // lib.optionalAttrs (h.timeout != null) {inherit (h) timeout;};
    hooks =
      aiLib.hooksByEvent ["PreToolUse" "PostToolUse"] (name: h: {
        matcher =
          if h.matcher == null
          then "*"
          else matcherFor h.matcher;
        hooks = [(handler name h)];
      })
      // aiLib.hooksByEvent ["SessionStart" "Stop"] handler;

    under = dir: suffix:
      lib.mapAttrs' (name: source:
        lib.nameValuePair ".gemini/config/${dir}/${name}${suffix}" {inherit source;});
  in
    lib.mkMerge [
      {applications.antigravity-cli.settings.agentMode = lib.mkDefault "auto";}
      (utils.mkHomeManagerUser {
        programs.antigravity-cli = {
          enable = true;
          inherit (cfg) package settings;
          mutableSettings = true;
          enableMcpIntegration = true;
          permissions = lib.mkIf (permissions != {}) permissions;
          context = lib.optionalAttrs (ai.context != "") {AGENTS = ai.context;};
          skills =
            aiLib.convert "command-skill" (aiLib.complete ai.commands)
            // aiLib.contentOf ai.skills;
        };
        home.file =
          under "rules" ".md" (aiLib.convert "antigravity-rule" (
            lib.optionalAttrs (tools != null) {
              tools = {
                source = null;
                text = tools;
              };
            }
            // aiLib.complete ai.rules
          ))
          // under "agents" ".md" (aiLib.convert "antigravity-agent" (aiLib.complete ai.agents))
          // under "plugins" "" cfg.plugins
          // lib.optionalAttrs (hooks != {}) {
            ".gemini/config/hooks.json".source = jsonFormat.generate "antigravity-hooks.json" {dotfiles = hooks;};
          };
      })
    ])
