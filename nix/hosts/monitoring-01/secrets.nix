{
  config,
  ...
}:

{
  sops = {
    # Decrypt with the VM's SSH host key. The matching age recipient is added
    # to .sops.yaml after the first boot.
    age.sshKeyPaths = [ "/etc/ssh/ssh_host_ed25519_key" ];

    secrets = {
      HA_TOKEN = {
        sopsFile = ../../../secrets/monitoring.yaml;
        format = "yaml";
      };
      GRAFANA_ADMIN_PASSWORD = {
        sopsFile = ../../../secrets/monitoring.yaml;
        format = "yaml";
      };
      GRAFANA_SECRET_KEY = {
        sopsFile = ../../../secrets/monitoring.yaml;
        format = "yaml";
      };
    };

    templates."grafana.env" = {
      content = ''
        GF_SECURITY_ADMIN_PASSWORD=${config.sops.placeholder.GRAFANA_ADMIN_PASSWORD}
        GF_SECURITY_SECRET_KEY=${config.sops.placeholder.GRAFANA_SECRET_KEY}
      '';
    };
  };
}
