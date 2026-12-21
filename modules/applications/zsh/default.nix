{
  utils,
  config,
  lib,
  pkgs,
  ...
}:
utils.mkAppModule {
  inherit config;
  path = "zsh";
  default = true;
  extraOptions = {
    package = lib.mkPackageOption pkgs "zsh" {};
  };
} (cfg:
    utils.mkHomeManagerUser {
      programs.zsh = {
        enable = true;
        package = cfg.package;
        # zsh's own aliases stay local; the `shell.aliases` bus (git, jj, …;
        # see modules/shell/README.md) is merged on top, so a bus entry wins
        # over a same-named local alias.
        shellAliases =
          {
            l = "ls -la";
            cl = "clear";
            "~" = "cd ~";
            "--" = "cd -";
            ".." = "cd ..";
            md = "mkdir -p";
            rd = "rmdir";
            d = "dirs -v | head -n 10";
            "1" = "cd -1";
            "2" = "cd -2";
            "3" = "cd -3";
            "4" = "cd -4";
            "5" = "cd -5";
            "6" = "cd -6";
            "7" = "cd -7";
            "8" = "cd -8";
            "9" = "cd -9";
          }
          // config.shell.aliases;
        history = {
          size = 50000;
          save = 10000;
          extended = true;
          expireDuplicatesFirst = true;
        };
        # zsh-only setup first, then every `shell.init` snippet in
        # attribute-name order (lib.attrValues is key-sorted).
        initContent =
          ''
            # inspiration taken from omz
            setopt auto_cd
            setopt auto_pushd
            setopt pushd_ignore_dups
            setopt pushdminus

            setopt auto_menu
            setopt complete_in_word
            setopt always_to_end
            unsetopt menu_complete
            unsetopt flowcontrol

            WORDCHARS=""

            zstyle ':completion:*:*:*:*:*' menu select
            zstyle ':completion:*' matcher-list 'm:{[:lower:][:upper:]}={[:upper:][:lower:]}' 'r:|=*' 'l:|=* r:|=*'
            zstyle ':completion:*' special-dirs true
            zstyle ':completion:*' use-cache yes
            zstyle ':completion:*:cd:*' tag-order local-directories directory-stack path-directories

            setopt hist_verify

            bindkey "^[[A" history-search-backward
            bindkey "^[[B" history-search-forward
            bindkey "^[[H" beginning-of-line
            bindkey "^[[F" end-of-line
            bindkey "^[[1;5C" forward-word
            bindkey "^[[1;5D" backward-word
            bindkey "^[[Z" reverse-menu-complete
            bindkey "^[[3~" delete-char
            bindkey "^X^E" edit-command-line
            bindkey " " magic-space

            autoload -U edit-command-line
            zle -N edit-command-line

            # Expand ... to ../.. as you type (rationalise-dot)
            function rationalise-dot() {
              if [[ $LBUFFER = *.. ]]; then
                LBUFFER+=/..
              else
                LBUFFER+=.
              fi
            }
            zle -N rationalise-dot
            bindkey . rationalise-dot
            bindkey -M isearch . self-insert

            WEZSESH_KEEP_PANE=1
          ''
          + "\n"
          + lib.concatStringsSep "\n" (lib.attrValues config.shell.init);
        # `.zshenv` is read by every zsh, so by the shells that coding agents and scripts start.
        # `initContent` only reaches the prompt.
        envExtra = ''
          if [[ ! -o interactive ]]; then
            # Agents write bash: an unmatched glob stays as typed, so `grep --include=*.go` runs.
            setopt NO_NOMATCH

            # And an unquoted `$var` splits into words (`R="rg -n"; $R needle`). Only in Claude Code's
            # shells, because zsh scripts and other programs' `zsh -c` rely on it not splitting.
            [[ -n $CLAUDECODE ]] && setopt SH_WORD_SPLIT

            # Inside a Nix dev shell `sed` is GNU, which takes the empty suffix of BSD's
            # in-place flag as its script. Dropping it there makes both spellings work.
            sed() {
              local -a args=("$@")
              local i
              for ((i = 1; i < $#args; i++)); do
                [[ $args[i] == -- ]] && break
                if [[ $args[i] =~ '^-[A-Za-z]*i$' && -z $args[i+1] ]]; then
                  command sed --version >/dev/null 2>&1 && args[i+1]=()
                  break
                fi
              done
              command sed "''${args[@]}"
            }
          fi
        '';
        autosuggestion.enable = true;
        syntaxHighlighting.enable = true;
      };
    })
