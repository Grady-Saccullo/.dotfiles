# What the tool modules (claude-code, codex, antigravity-cli) share to turn `ai.*` into their formats.
{
  lib,
  pkgs,
  utils,
  ai,
}: let
  # Entries with neither `source` nor `text` are left for the assertion in ./default.nix to report.
  complete = entries:
    lib.filterAttrs (_: e: e.source != null || e.text != null) (utils.enabled entries);

  hookAdapter = pkgs.buildGoModule {
    pname = "hook-adapter";
    version = "1";
    src = ./hook-adapter;
    vendorHash = null;
    meta.mainProgram = "hook-adapter";
  };

  fileOf = name: e:
    if e.source != null
    then e.source
    else pkgs.writeText "${name}.md" e.text;

  toolLine = name: t:
    "- `${t.command or name}`: ${t.purpose}."
    + lib.optionalString ((t.replaces or null) != null) " Use it instead of ${t.replaces}."
    + lib.optionalString ((t.example or null) != null) " Example: `${t.example}`.";

  # "Bash(git status:*)" -> ["git" "status"]; null for a rule that is not a plain command prefix.
  commandPrefix = rule: let
    m = builtins.match "Bash\\(([A-Za-z0-9_./=@ -]+)(:| )\\*\\)" rule;
  in
    if m == null
    then null
    else lib.filter (w: w != "") (lib.splitString " " (lib.head m));

  # The tools rule, or null when there is nothing to list. `harnessTools` are the consumer's own lines.
  toolsRule = harnessTools: let
    lines = lib.mapAttrsToList toolLine (utils.enabled ai.tools) ++ lib.mapAttrsToList toolLine harnessTools;
  in
    if lines == []
    then null
    else lib.concatLines (["# Tools on this machine" ""] ++ lines);
in {
  inherit hookAdapter toolsRule;

  contentOf = entries: lib.mapAttrs (_: utils.content) (complete entries);

  # Context, tools and rules as one file at `path`, for tools without Claude Code's rule files.
  instructionsAt = path: let
    tools = toolsRule {};
    parts =
      lib.optional (ai.context != "") (pkgs.writeText "context.md" ai.context)
      ++ lib.optional (tools != null) (pkgs.writeText "tools.md" tools)
      ++ lib.mapAttrsToList fileOf (complete ai.rules);
  in
    lib.optionalAttrs (parts != []) {
      ${path}.source = pkgs.runCommandLocal "ai-instructions.md" {} ''
        for part in ${lib.concatMapStringsSep " " (p: "${p}") parts}; do
          cat "$part"
          echo
        done > "$out"
      '';
    };

  # `ai.permissions.<kind>` as word lists. Other Claude Code rules (`Read(...)`, `WebFetch`) are dropped.
  commandPrefixes = kind: lib.filter (p: p != null) (map commandPrefix (lib.unique ai.permissions.${kind}));

  # hooksByEvent <events> <mkGroup>: event -> [group], for the events a tool has, in name order.
  hooksByEvent = events: mkGroup:
    lib.filterAttrs (_: groups: groups != []) (lib.genAttrs events (event:
        lib.mapAttrsToList mkGroup (lib.filterAttrs (_: h: h.event == event) (utils.enabled ai.hooks))));

  # The command that runs a hook written for Claude Code inside another tool.
  hookCommand = tool: name: h: let
    script =
      if builtins.isString h.script && !lib.hasPrefix builtins.storeDir h.script
      then pkgs.writeText "ai-hook-${name}" h.script
      else h.script;
  in "${lib.getExe hookAdapter} ${tool} ${script}";
}
