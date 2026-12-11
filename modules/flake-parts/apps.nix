{self, ...}: {
  perSystem = {
    config,
    system,
    pkgs,
    lib,
    ...
  }: let
    # Only format needs the formatters, so they stay out of switch's closure.
    extraInputs.format = [config.formatter];
    mkApp = name: {
      type = "app";
      program = "${(pkgs.writeScriptBin name ''
        #!/usr/bin/env bash
        PATH=${lib.makeBinPath ([pkgs.alejandra pkgs.jq pkgs.fzf] ++ extraInputs.${name} or [])}:$PATH
        echo "Running ${name} for ${system}"
        exec ${self}/apps/${name} "$@"
      '')}/bin/${name}";
    };
  in {
    apps = with builtins;
      listToAttrs (
        map (appName: {
          name = appName;
          value = mkApp appName;
        })
        (attrNames (readDir "${self}/apps"))
      );
  };
}
