{
  config,
  inputs,
  pkgs,
  ...
}:

{
  imports = [
    inputs.disko.nixosModules.disko
    inputs.sops-nix.nixosModules.sops
    ./disko.nix
    ./grafana.nix
    ./secrets.nix
  ];

  nixpkgs.hostPlatform = "x86_64-linux";

  boot.loader.systemd-boot.enable = true;
  boot.loader.efi.canTouchEfiVariables = true;

  # PVE exposes the system disk as virtio-scsi; without these the initrd
  # cannot find /dev/disk/by-partlabel/disk-main-root.
  boot.initrd.availableKernelModules = [
    "virtio_pci"
    "virtio_scsi"
    "sd_mod"
  ];

  networking.hostName = "monitoring-01";

  # The VM uses a DHCP reservation on the router. Keep the PVE MAC fixed so
  # the address survives VM re-creation.
  networking.useDHCP = true;

  # Match the deployed site so logs and scheduled jobs line up with operators.
  time.timeZone = "Asia/Tokyo";
  i18n.defaultLocale = "en_US.UTF-8";

  nix.settings.experimental-features = [
    "nix-command"
    "flakes"
  ];

  nix.gc = {
    automatic = true;
    dates = "daily";
    options = "--delete-older-than 7d";
  };

  services.openssh = {
    enable = true;
    settings = {
      AuthenticationMethods = "publickey";
      KbdInteractiveAuthentication = false;
      PubkeyAuthentication = true;
    };
  };

  users.users.root.openssh.authorizedKeys.keys = [
    "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIIsL/08gzz5N0JmhfyeBTOSUG1ObAeYS99u39ScgW3Oj"
  ];

  services.qemuGuest.enable = true;
  services.tailscale.enable = true;

  services.prometheus.exporters.node = {
    enable = true;
    # Keep host metrics private because VictoriaMetrics scrapes them locally.
    listenAddress = "127.0.0.1";
  };

  services.victoriametrics = {
    enable = true;
    # Keep enough history for the OpenCode per-model daily backfill and trend
    # charts. The data volume is small for this VM.
    retentionPeriod = "1y";
    # Grafana is the only reader; do not expose the TSDB to the LAN.
    listenAddress = "127.0.0.1:8428";

    # The HA token is a runtime credential, so the build-time config check
    # cannot see it.
    checkConfig = false;

    prometheusConfig.scrape_configs = [
      {
        job_name = "homeassistant";
        scrape_interval = "60s";
        metrics_path = "/api/prometheus";
        authorization = {
          type = "Bearer";
          credentials_file = "/run/credentials/victoriametrics.service/ha_token";
        };
        static_configs = [
          { targets = [ "192.168.10.101:8123" ]; }
        ];
      }
      {
        job_name = "node";
        scrape_interval = "30s";
        static_configs = [
          { targets = [ "127.0.0.1:9100" ]; }
        ];
      }
    ];
  };

  systemd.services.victoriametrics = {
    serviceConfig.LoadCredential = [
      "ha_token:${config.sops.secrets.HA_TOKEN.path}"
    ];
  };

  networking.firewall.trustedInterfaces = [ "tailscale0" ];

  systemd.services.tailscale-serve = {
    description = "Serve Grafana on the tailnet HTTPS endpoint";
    after = [ "tailscaled.service" ];
    wants = [ "tailscaled.service" ];
    wantedBy = [ "multi-user.target" ];
    serviceConfig = {
      Type = "oneshot";
      RemainAfterExit = true;
      ExecStart = [
        "${config.services.tailscale.package}/bin/tailscale serve --bg 3000"
        "${config.services.tailscale.package}/bin/tailscale serve --bg --tcp 8428 tcp://127.0.0.1:8428"
      ];
    };
  };

  environment.systemPackages = with pkgs; [
    curl
    jq
    vim
  ];

  system.stateVersion = "26.11";
}
