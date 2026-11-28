# home-infra

おうち監視システムです。

- Hypervisor: Proxmox VE 9.2 (Debian)
- Home Assistant: SwitchBot Meter Plus（Bluetooth）を取り込み、Prometheus形式で公開
- Monitoring VM: NixOS `monitoring-01`（Grafana + VictoriaMetrics）
- Data source: SwitchBot Meter Plus（Home Assistant経由）、OpenCode利用統計（全体・モデル別、WSLからtailnet経由）
- Deployment: `nixos-anywhere`（初回）、`deploy-rs`（以降）

構成の詳細は [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) を参照してください。
