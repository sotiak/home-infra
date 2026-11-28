{
  description = "home-infra";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs";
    blueprint = {
      url = "github:numtide/blueprint";
      inputs.nixpkgs.follows = "nixpkgs";
    };
    git-hooks = {
      url = "github:cachix/git-hooks.nix";
      inputs.nixpkgs.follows = "nixpkgs";
    };
    treefmt = {
      url = "github:numtide/treefmt-nix";
      inputs.nixpkgs.follows = "nixpkgs";
    };
    sops-nix = {
      url = "github:Mic92/sops-nix";
      inputs.nixpkgs.follows = "nixpkgs";
    };
    deploy-rs = {
      url = "github:serokell/deploy-rs";
      inputs.nixpkgs.follows = "nixpkgs";
    };
    disko = {
      url = "github:nix-community/disko";
      inputs.nixpkgs.follows = "nixpkgs";
    };
  };

  outputs =
    inputs@{ self, ... }:
    let
      blueprintOutputs = inputs.blueprint {
        inherit inputs;

        # Keep the project-level layout under nix/ so app code and host code do
        # not get mixed together as the infrastructure grows.
        prefix = "nix/";

        # Only the monitoring VM is NixOS; no Darwin hosts are managed here.
        systems = [ "x86_64-linux" ];
      };
    in
    blueprintOutputs
    // {
      deploy.nodes.monitoring-01 = {
        hostname = "monitoring-01";
        sshUser = "root";
        sshOpts = [
          "-i"
          "/home/sk/.ssh/nixos_pi_ed25519"
        ];
        profiles.system = {
          user = "root";
          path = inputs.deploy-rs.lib.x86_64-linux.activate.nixos self.nixosConfigurations.monitoring-01;
        };
      };

      checks = (blueprintOutputs.checks or { }) // {
        x86_64-linux =
          (blueprintOutputs.checks.x86_64-linux or { })
          // (inputs.deploy-rs.lib.x86_64-linux.deployChecks self.deploy);
      };
    };
}
