# Proxmox VE

## ホスト

- Proxmox VE 9.2.32（Debianベース）、シングルノード
- 8 vCPU / 15GB RAM
- ストレージ: `local-lvm` 約360GB、`local` 約94GB
- ネットワーク: `vmbr0` = 192.168.10.100/24、gateway / DNS = 192.168.10.1
- Tailscale: `pve` (100.97.32.115)

PVEホスト自体はNixでは管理しません。構成変更はこのドキュメントに記録します。

## ゲスト

| VMID | 名前 | 用途 | リソース | LAN IP |
|---|---|---|---|---|
| 100 | homeassistant | Home Assistant OS | 2 vCPU / 4GB / 64GB | 192.168.10.101 |
| 101 | monitoring-01 | NixOS（Grafana + VictoriaMetrics） | 2 vCPU / 2GB / 32GB | 192.168.10.102 |

- VM 100は既存の手動管理です。
- VM 101はこのリポジトリで管理します。
- VM 101のMACアドレスはPVE側で固定し、ルーターのDHCP固定割当で192.168.10.102を割り当てます。

## monitoring-01 の作成

PVEのWeb UIでVM 101を作成します。

1. **Create VM**
   - Name: `monitoring-01`
   - VM ID: `101`
   - Start at boot: 有効
2. **OS**
   - Use CD/DVD disc image: NixOS 26.11 minimal ISO（`local`ストレージにアップロード）
   - Guest OS type: Linux
3. **System**
   - Machine: `q35`
   - BIOS: `OVMF (UEFI)`
   - EFI disk: `local-lvm`、4M、pre-enrolled keysは無効
   - QEMU Guest Agent: 有効
4. **Disks**
   - Bus/Device: `SCSI`、`VirtIO SCSI single`
   - Storage: `local-lvm`
   - Size: `32GB`
   - Discard: 有効
   - SSD emulation: 有効
5. **CPU**
   - Sockets: `1`、Cores: `2`
   - Type: `host`
6. **Memory**
   - `2048 MB`
7. **Network**
   - Bridge: `vmbr0`
   - Model: `VirtIO`
   - MAC address: 固定値を使う（DHCP予約に登録する）
8. 作成後、ISOを接続したまま起動する

### インストーラの起動

1. PVEのコンソールでNixOSインストーラを起動する
2. `nixos`ユーザーのパスワードを設定する

   ```sh
   passwd
   ```

3. `ip addr`でIPアドレスを確認する（DHCP予約で192.168.10.102になる想定）
4. インストール完了後、CD/DVDからISOを取り外す

インストール手順は [docs/DEPLOY.md](DEPLOY.md) を参照してください。

## 注意

- PVEホストのバックアップ、HAのバックアップ、PVEのクラスタ/HA構成はこのリポジトリの対象外です。
- PVEホストのメトリクスをGrafanaで見たくなったら、監視VMに`prometheus-pve-exporter`を追加します（今回はスコープ外）。
