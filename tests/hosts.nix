# Evaluated by tests/{ai,secrets,switch,codesign,home-manager}.sh (`ai`, `secrets`, `switch`, `codesign`,
# `homeManager`): small hosts reduced to plain values, so the tests compare them and build nothing.
{flake}: let
  inherit (flake.inputs.nixpkgs-unstable) lib;
  host = modules:
    (flake.lib.mkDarwinHost {
      system = "aarch64-darwin";
      user = "test";
      inherit modules;
    })
    .config;
  drv = pkg:
    if pkg == null
    then null
    else pkg.drvPath;
  summary = config: {
    secretsHook = drv config.secrets.hook;
    switchHook = drv config.switch.hook;
    # A host with a failing switch assertion refuses to give a plan.
    plan = let
      result = builtins.tryEval (builtins.deepSeq config.switch.plan config.switch.plan);
    in
      if result.success
      then result.value
      else "refused";
    failing = map (a: a.message) (lib.filter (a: !a.assertion) config.assertions);
  };
  # What the host's own pkgs build for a preset, to compare the defaults against.
  utils = import "${flake}/modules/flake-parts/utils.nix" {
    inherit lib;
    me.user = "test";
    machineType = "darwin";
  };
  preset = config: readCommand:
    drv (utils.secrets.mkReadCommandHook {
      pkgs = config.nixpkgs.pkgs;
      inherit readCommand;
    });
  # steps <attrs of step name -> step without its package>: each step gets a package named after it.
  steps = defs: {pkgs, ...}: {
    switch.steps =
      lib.mapAttrs (name: def: {package = pkgs.writeShellScriptBin "${name}-step" "";} // def) defs;
  };
  hook = name: {pkgs, ...}: {secrets.hook = pkgs.writeShellScriptBin name "";};
  none = host [];
  op = host [{secrets.backend = "op";}];
in {
  secrets = {
    none = summary none;
    op = summary op // {expected = preset op ["op" "read" "--no-newline"];};
    custom = summary (host [(hook "my-hook")]);
    mcpWithoutHook = summary (host [
      {
        ai.mcpServers.x = {
          command = "/bin/x";
          env.T.secret = "t";
        };
      }
    ]);
  };

  switch = {
    none = summary none;
    op = summary op // {expected = preset op ["op" "read" "--no-newline"];};
    opWithSecrets = summary (host [
      {secrets.backend = "op";}
      (steps {
        login = {
          phase = "preBuild";
          secrets.token = "op://Vault/item/field";
        };
      })
    ]);
    custom = summary (host [
      (hook "my-hook")
      (steps {
        zz-push = {
          phase = "postSwitch";
          secrets.token = ["--field" "p"];
          settings = {
            cache = "my-cache";
            n = [1 2];
          };
        };
        aa-login = {
          phase = "preBuild";
          secrets.token = "r";
        };
        plain.phase = "postSwitch";
        off = {
          enable = false;
          phase = "preBuild";
          secrets.x = "x";
        };
      })
    ]);
    switchHookOnly = summary (host [
      ({pkgs, ...}: {switch.hook = pkgs.writeShellScriptBin "switch-only-hook" "";})
      (steps {
        login = {
          phase = "preBuild";
          secrets.token = "r";
        };
      })
    ]);
    switchHookOverrides = summary (host [
      {secrets.backend = "op";}
      ({pkgs, ...}: {switch.hook = pkgs.writeShellScriptBin "other-hook" "";})
      (steps {
        login = {
          phase = "preBuild";
          secrets.token = "r";
        };
      })
    ]);
    noStepSecrets = summary (host [(hook "my-hook") (steps {plain.phase = "postSwitch";})]);
    secretsWithoutHook = summary (host [
      (steps {
        needs = {
          phase = "preBuild";
          secrets.token = "t";
        };
      })
    ]);
    disabledWithoutHook = summary (host [
      (steps {
        off = {
          enable = false;
          phase = "preBuild";
          secrets.token = "t";
        };
      })
    ]);
    badNames = summary (host [
      (hook "my-hook")
      (steps {
        "a.b" = {
          phase = "preBuild";
          secrets."x.y" = "t";
        };
      })
    ]);
    removedCachix = summary (host [
      {
        cachix = {
          cache = "my-cache";
          backend = "op";
          hook = null;
          readToken = "r";
          pushToken = "p";
        };
      }
    ]);
  };

  codesign = let
    summary = config: let
      hm = config.home-manager.users.test;
      named = name: lib.any (p: lib.getName p == name);
    in {
      after = hm.home.activation.codesignApps.after or null;
      failing = map (a: a.message) (lib.filter (a: !a.assertion) config.assertions);
      aerospace = lib.optionalAttrs config.applications.aerospace.enable {
        command = lib.last config.launchd.user.agents.aerospace.serviceConfig.ProgramArguments;
        app = {
          home = named "aerospace" hm.home.packages;
          system = named "aerospace" config.environment.systemPackages;
        };
        cli = named "aerospace-cli" config.environment.systemPackages;
        restarts = hm.home.activation ? restartAerospace;
      };
    };
    on.codesign.enable = true;
    aerospace.applications.aerospace.enable = true;
  in {
    none = summary none;
    on = summary (host [on]);
    linkedApps = summary (host [on {home-manager.users.test.targets.darwin.copyApps.enable = false;}]);
    aerospace = summary (host [aerospace]);
    aerospaceSigned = summary (host [aerospace on]);
  };

  brave = let
    summary = config: {
      activation = config.system.activationScripts.extraActivation.text;
      homeFiles =
        lib.attrNames (lib.filterAttrs (_: f: lib.hasInfix "BraveSoftware" f.target)
          config.home-manager.users.test.home.file);
    };
    on.applications.brave.enable = true;
  in {
    off = summary none;
    on = summary (host [on]);
    bus = summary (host [
      on
      {
        browser.extensions.chromium = {
          kept.id = "keptkeptkeptkeptkeptkeptkeptkept";
          dropped = {
            id = "droppeddroppeddroppeddroppeddrop";
            enable = false;
          };
        };
      }
    ]);
  };

  # The files Codex and Antigravity get. tests/ai.sh builds `files` and reads the rest as values.
  ai = let
    config = host [
      ({pkgs, ...}: {
        applications.codex.plugins.named = pkgs.runCommandLocal "other-name" {} "mkdir $out";
      })
      {
        applications.codex.enable = true;
        applications.antigravity-cli.enable = true;
        ai = {
          context = "CONTEXT-MARK";
          permissions = {
            allow = ["Bash(foo bar:*)" "Read(/tmp/**)" "Bash(exact)" "Bash(a; b:*)"];
            deny = ["Bash(rm -rf:*)"];
          };
          mcpServers = {
            local = {
              command = "/bin/x";
              args = ["serve"];
              alwaysLoad = true;
            };
            remote = {
              url = "https://example.com/mcp";
              headers.X-Test = "1";
            };
            fileEnv = {
              command = "/bin/y";
              env.TOKEN.file = "/run/token";
            };
          };
          hooks.off = {
            enable = false;
            event = "Stop";
            script = "OFF-MARK";
          };
          hooks.elsewhere = {
            event = "Notification";
            script = "exit 0";
          };
        };
      }
    ];
    hm = config.home-manager.users.test;
    source = name: hm.home.file.${name}.source;
  in {
    codexSettings = hm.programs.codex.settings;
    mcpRegistry = hm.programs.mcp.servers;
    codexPlugins = map (p: p.pname) hm.programs.codex.plugins;
    codexRules = hm.programs.codex.rules.ai;
    antigravitySettings = {inherit (hm.programs.antigravity-cli) settings permissions;};
    claudeOff = !(lib.any (lib.hasInfix ".claude") (lib.attrNames hm.home.file));
    files = config.nixpkgs.pkgs.linkFarm "ai-files" {
      "requirements.toml" = config.environment.etc."codex/requirements.toml".source;
      "hooks.json" = source ".gemini/config/hooks.json";
      "AGENTS.md" = source ".codex/AGENTS.md";
      "gemini-AGENTS.md" = source ".gemini/AGENTS.md";
    };
  };

  homeManager = {
    inherit (none.home-manager) backupFileExtension useGlobalPkgs useUserPackages;
    xdg = none.home-manager.users.test.xdg.enable;
  };
}
