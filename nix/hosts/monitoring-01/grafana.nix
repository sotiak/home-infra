{
  config,
  ...
}:

{
  services.grafana = {
    # NOTE: Private network use only.
    enable = true;
    provision.datasources.settings = {
      datasources = [
        {
          name = "VictoriaMetrics";
          type = "prometheus";
          uid = "victoriametrics";
          isDefault = true;
          # Query over loopback so dashboards stay usable even if LAN routing changes.
          url = "http://127.0.0.1:8428";
          editable = false;
        }
      ];
    };
    provision.dashboards.settings.providers = [
      {
        name = "default";
        # Keep dashboards next to the host that serves them.
        options.path = ./grafana/dashboards;
      }
    ];
    settings = {
      # Grafana expands $__env{} from the environment file below. The NixOS
      # module requires this option to be non-empty, but the real value is
      # never written to the Nix store.
      security.secret_key = "$__env{GRAFANA_SECRET_KEY}";
      server = {
        # `tailscale serve` fronts this on 443 for the tailnet.
        http_addr = "127.0.0.1";
        http_port = 3000;
        root_url = "https://monitoring-01.tail852c00.ts.net/";
        domain = "monitoring-01.tail852c00.ts.net";
      };
    };
  };

  systemd.services.grafana = {
    # Grafana reads GF_SECURITY_* from the environment, so the admin password
    # and signing key never live in the Nix store.
    serviceConfig.EnvironmentFile = config.sops.templates."grafana.env".path;
  };
}
