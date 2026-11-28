{
  inputs,
  pkgs,
  system,
  ...
}:

let
  git-hooks = inputs.git-hooks.lib.${system};
  formatter = import ../formatter.nix {
    inherit inputs pkgs;
  };
  preCommitCheck = git-hooks.run {
    src = ../..;
    hooks.betterleaks = {
      enable = true;
      name = "Detect hardcoded secrets";
      description = "Detect hardcoded secrets using Betterleaks";
      # Pin the repo config explicitly so pre-commit keeps honoring the local
      # allowlist even if the hook runs from a different working directory.
      entry = "betterleaks git --config .betterleaks.toml --pre-commit --redact --staged --no-banner -v";
      language = "system";
      pass_filenames = false;
      stages = [ "pre-commit" ];
      package = pkgs.betterleaks;
    };
    hooks.treefmt = {
      enable = true;
      package = formatter;
    };
  };
in
pkgs.mkShell {
  # Project-scoped path to the host-side sops-nix secret.
  ATERM_PASSWORD_FILE = "/run/secrets/aterm-password";

  # The aterm CLI is pure Go; keep cgo (and gcc) out of the shell.
  CGO_ENABLED = "0";

  packages =
    (with pkgs; [
      # Keep the shell focused on the tools we use locally so editing and
      # formatting stay predictable during day-to-day host work.
      deploy-rs
      go
      nixd
      nixos-anywhere
      # Make direnv able to decrypt the checked-in secret source instead of
      # relying on whatever happens to be installed on the host machine.
      sops
      ssh-to-age
    ])
    ++ preCommitCheck.enabledPackages;

  shellHook = preCommitCheck.shellHook;
}
