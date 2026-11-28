# Architecture

## 目的

このリポジトリは、自宅のProxmox VE上で動く監視VMをNixOSで管理するためのものです。SwitchBot Meter Plusの温湿度をHome Assistant経由で取得し、WSL上のOpenCodeの利用統計とあわせてVictoriaMetricsに保存してGrafanaで可視化します。

PVEホストとHome Assistant VMは既存の手動管理のままとし、このリポジトリではNixOSゲストだけを宣言的に管理します。

## システム全体

```text
SwitchBot Meter Plus
        │ Bluetooth (Home Assistant の switchbot 統合)
        ▼
Home Assistant VM (PVE VM 100, 192.168.10.101)
        │ /api/prometheus + Bearer token
        ▼
monitoring-01 VM (PVE VM 101, NixOS, 192.168.10.102)
        ├─ VictoriaMetrics 127.0.0.1:8428
        ├─ Grafana 127.0.0.1:3000（tailscale serve 443）
        ├─ node-exporter 127.0.0.1:9100
        └─ Tailscale（tailscale serve TCP 8428）

WSL (e14-wsl)
  └─ OpenCode + systemd user timer（1分間隔）
        │ /api/v1/import/prometheus
        ▼
monitoring-01 の tailnet TCP 8428 → VictoriaMetrics

PVE 9.2 (Debian, 192.168.10.100)
  ├─ VM 100 homeassistant（手動管理）
  └─ VM 101 monitoring-01（このリポジトリで管理）
```

## コンポーネント

### PVEホスト

- Proxmox VE 9.2.32（Debianベース）のシングルノードです。
- ホスト自体の設定はNixでは管理せず、[docs/PVE.md](PVE.md) に構成とVM作成手順を記録します。
- 既存のHome Assistant VM（VM 100）はそのまま動かします。

### Home Assistant

- SwitchBot Meter Plusを公式の`switchbot`統合（Bluetooth）で取り込んでいます。
- `prometheus`統合で、温湿度とバッテリーの3エンティティだけを`/api/prometheus`に公開します。
- 認証はlong-lived access tokenです。
- HAの設定は手動管理で、手順は [docs/HA.md](HA.md) に残します。

### monitoring-01

- NixOSのVMです。Grafana、VictoriaMetrics、node-exporter、Tailscale、qemu-guest-agentを動かします。
- VictoriaMetricsはlocalhostだけで待ち受け、HAを60秒間隔、自分自身のnode-exporterを30秒間隔でスクレイプします。
- Grafanaはlocalhostで待ち受け、`tailscale serve`でtailnetにHTTPS公開します。VictoriaMetricsをデータソースとしてprovisioningし、`condition`と`agents`のダッシュボードを配置します。
- `tailscale serve --tcp 8428`でVictoriaMetricsの書き込み口もtailnetにだけ公開し、WSLの収集スクリプトからのメトリクスを受けます。LANには公開しません。
- HAトークンとGrafanaの認証情報はsops-nixで管理します。

### デプロイ

- 初回はNixOSインストーラISOから`nixos-anywhere`でインストールします。
- 以降は`deploy-rs`でTailscale名`monitoring-01`にデプロイします。
- deploy-rsの`magicRollback`と`autoRollback`は既定で有効です。

## データフロー

```text
SwitchBot Meter Plus
  → Home Assistant (Bluetooth)
  → HA Prometheus integration (`/api/prometheus`)
  → VictoriaMetrics (scrape every 60s)
  → Grafana (Provisioned dashboard `condition`)

OpenCode (WSL)
  → `opencode stats --all --tools --json`（公式統計API: 全体・モデル別・ツール別の累計）
  → systemd user timer（1分間隔）
  → VictoriaMetrics (`/api/v1/import/prometheus`, tailnet TCP 8428)
  → Grafana (Provisioned dashboard `opencode`)
```

## 設計上の判断

### 自作アプリをやめてHome Assistantに寄せる

以前はGo製のpollerがSwitchBot Cloud APIを叩いていました。現在はHAがMeter PlusをBluetoothで取り込んでいるため、HAの`prometheus`統合をそのまま使います。新しいデーモンを増やさず、自作コードの保守も不要になります。

### VMを使う（LXCではなく）

NixOSをPVEのLXCで動かすのは、特権・ネスト設定やsystemd周りでPVEホストに依存しやすい構成です。VMなら`nixos-anywhere`で初期導入でき、PVEホストから独立して再起動・移行できます。

### PVEホストはDebianのまま

既存のHA VMが動いているホストをNixOS化（proxmox-nixos）すると、HAの再構築とPVE更新の追従リスクを負います。ハイパーバイザは安定優先とし、NixOSゲストだけをこのリポジトリで管理します。

### VictoriaMetricsはlocalhostで待ち受け、tailnetにだけ公開する

VictoriaMetricsは`127.0.0.1:8428`で待ち受けます。Grafanaは同じVMのloopbackを参照します。WSLの収集スクリプトは`tailscale serve --tcp 8428`経由でtailnetから書き込みます。DBをLANに公開しない点は変わりません。

### OpenCodeの収集はNixでパッケージ化したshell + systemd timer

OpenCodeの利用統計は、WSL上のsystemd user timerが1分ごとに`opencode stats --all --tools --json`を実行し、Prometheus形式でVictoriaMetricsへ送ります。`opencode stats`は公式の統計API（`/api/experimental/session/stats`）を呼ぶCLIで、SQLiteを直接読みません。常駐プロセスや独自アプリを増やさず、累計値をgaugeとして再送するだけにしています。収集スクリプトは`writeShellApplication`でパッケージ化し、`opencode` / `jq` / `curl`のパスをNixの`runtimeInputs`で固定します。unitはdotfilesリポジトリ（`nix/hosts/wsl/users/sk/`）で管理します。

統計APIは生涯の累計値を返すため、差分を計算せず現在値をそのまま再送します。収集が一時的に止まっても、復旧後の最初の実行で最新値に追いつきます。

モデル別のコスト・トークン・ステップ数は、統計APIの`models`配列から`opencode_model_*_total`として送ります。日別のモデル別内訳はAPIが返さないため、ダッシュボードには出しません。コストが0の期間はAPIの値（0）をそのまま使います。

ツールの信頼性は、統計APIの`tools.usage`（ツール別のcalls / succeeded / failed / unfinished / durationP50）から`opencode_tool_*_by_tool_total`として送ります。エラーメッセージや日別の失敗内訳はAPIに含まれないため取得しません。

`agents`ダッシュボードには、全体の累計に加えてモデル別の累計コスト（円グラフ）、実効コスト（$ / 1Mトークン）、モデル別トークン、ツール別失敗を表示します。実効コストは統計APIのコストとトークン数の比です。

### sops-nix

HAトークン、Grafanaの管理者パスワード、Grafanaの署名キーは`secrets/monitoring.yaml`に暗号化して保存します。監視VMのSSHホスト鍵をage recipientに追加して復号します。

## 障害境界

- SwitchBotのBluetoothが届かない場合: HAのエンティティが`unavailable`になり、メトリクスは欠測します。
- HAが停止した場合: VictoriaMetricsのスクレイプが失敗し、温湿度メトリクスが欠測します。
- WSLまたはTailscaleが停止した場合: OpenCodeのメトリクスは欠測します。復旧後1分以内の実行で最新の累計値に追いつきます。
- 監視VMが停止した場合: GrafanaとVictoriaMetricsが停止します。PVEのUI/SSHは別経路で利用できます。
- デプロイ失敗時: deploy-rsが直前の世代へロールバックします。

## リポジトリ構成

```text
flake.nix
nix/
  hosts/monitoring-01/
    configuration.nix
    disko.nix
    secrets.nix
    grafana.nix
    grafana/dashboards/condition.json
    grafana/dashboards/agents.json
  devshells/default.nix
  formatter.nix
  treefmt.nix
secrets/
  monitoring.yaml
  regza.yaml
docs/
  PVE.md
  HA.md
  DEPLOY.md
  TROUBLESHOOTING.md
```

## 今後の拡張

- PVEホスト自体のメトリクスが必要になったら、監視VMに`prometheus-pve-exporter`を追加する。
- アラートが必要になったら、vmalertなどを追加する。
- OpenCodeのトレースやツール単位の詳細が欲しくなったら、`@devtheops/opencode-plugin-otel`をOTLPでVictoriaMetricsの`/opentelemetry/v1/metrics`へ送る。ただし履歴は収集開始後からのみになる。
- Home Assistantの設定をGit管理したくなったら、HA側のバックアップやアドオンを検討する。
