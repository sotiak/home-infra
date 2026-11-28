# Deploy

## 前提

- WSLにNixとdirenvが入っている
- `pve`（100.97.32.115）と`monitoring-01`にSSHできる
- PVEのWeb UI / コンソールにアクセスできる（初回インストールのみ）
- `gpg`に `.sops.yaml` のPGP鍵が入っている

## 初回インストール

### 1. VMを作成する

[docs/PVE.md](PVE.md) の手順でVM 101を作成し、NixOS 26.11のminimal ISOを接続します。

### 2. インストーラにSSHできるようにする

PVEのコンソールで`nixos`ユーザーのパスワードを設定します。

```sh
passwd
```

WSLから公開鍵を登録します。

```sh
ssh-copy-id -i ~/.ssh/nixos_pi_ed25519.pub \
  -o ProxyJump=root@100.97.32.115 \
  nixos@192.168.10.102
```

### 3. nixos-anywhereでインストールする

```sh
nixos-anywhere --flake "path:$PWD#monitoring-01" \
  --target-host nixos@192.168.10.102 \
  --ssh-option ProxyJump=root@100.97.32.115 \
  --ssh-option StrictHostKeyChecking=accept-new
```

flakeはgitの追跡ファイルだけをソースにするため、未コミットの新規ファイルは `.#` では見えません。初回は `path:$PWD` を使うか、先に `git add` してください。

- `disko`がVMの`/dev/sda`を初期化します。既存データは消えます
- インストール後は自動で再起動します
- PVEのCD/DVDからISOを取り外してください

### 4. Tailscaleに参加させる

```sh
# インストーラとインストール後のホスト鍵は別物なので、古いknown_hostsを消す
ssh-keygen -R 192.168.10.102 2>/dev/null || true
ssh -o StrictHostKeyChecking=accept-new \
  -J root@100.97.32.115 root@192.168.10.102
tailscale up
```

表示されたURLをブラウザで開いて認証します。Tailscale上の名前が`monitoring-01`になっていることを確認します。

```sh
tailscale status | grep monitoring-01
```

### 5. VMのSSHホスト鍵をsopsのrecipientに追加する

```sh
ssh -J root@100.97.32.115 root@192.168.10.102 \
  cat /etc/ssh/ssh_host_ed25519_key.pub | ssh-to-age
```

出力された`age1...`を `.sops.yaml` の `secrets/monitoring.yaml` ルールに追加します。

```yaml
  - path_regex: ^secrets/monitoring\.yaml$
    age: >-
      age1...
    pgp: >-
      30B3D66B945D4F401B63338C0D24BF6D3FBDACB0
```

既存の `secrets/monitoring.yaml` を新しいrecipientで再暗号化します。

```sh
sops updatekeys secrets/monitoring.yaml
```

### 6. HAトークンとGrafanaの認証情報を入れる

[docs/HA.md](HA.md) の手順でHAの長期アクセストークンを作成します。

```sh
sops secrets/monitoring.yaml
```

次の3つを置き換えます。

- `HA_TOKEN`: HAの長期アクセストークン
- `GRAFANA_ADMIN_PASSWORD`: 任意のパスワード（例: `openssl rand -hex 24`）
- `GRAFANA_SECRET_KEY`: 任意の乱数（例: `openssl rand -hex 32`）

### 7. デプロイする

```sh
deploy "path:$PWD#monitoring-01"
```

コミット後は `deploy .#monitoring-01` でも構いません。

- `deploy-rs`はWSL側でビルドし、VMにコピーして切り替えます
- `magicRollback` / `autoRollback` が有効なので、失敗時は直前の世代に戻ります
- 初回インストール直後はVMのホスト鍵がsopsのrecipientに無いため、`sops-install-secrets`が失敗してGrafana/VictoriaMetricsが起動していない場合があります。上のrecipient追加と`deploy`で解消します

### 8. 動作確認

Grafana:

```text
http://monitoring-01:3000
```

- ユーザー: `admin`
- パスワード: `GRAFANA_ADMIN_PASSWORD`

VictoriaMetricsのスクレイプ確認:

```sh
ssh root@monitoring-01 \
  "curl -fsS 'http://127.0.0.1:8428/api/v1/query?query=up'"
```

HAのジョブが`1`になっていれば成功です。

tailnetからの書き込み口:

```sh
curl -fsS http://monitoring-01.tail852c00.ts.net:8428/health
```

`OK`が返れば、`tailscale serve --tcp 8428`が有効です。Grafanaの`Agents`ダッシュボードにセッション数や累計コスト、モデル別コストが表示されていれば、WSL側の収集も動いています。

モデル別メトリクスの確認:

```sh
ssh root@monitoring-01 \
  "curl -fsS 'http://127.0.0.1:8428/api/v1/query?query=opencode_model_cost_usd_total'"
```

## 2回目以降

```sh
deploy .#monitoring-01
```

- ビルドはWSL側（`remoteBuild = false`）
- 接続先はTailscale MagicDNSの`monitoring-01`
- 構成を変えたら`git diff`を確認してからデプロイする
- flakeはgit追跡ファイルだけをソースにするため、新規ファイルが未コミットの間は`deploy "path:$PWD#monitoring-01"`を使う

## OpenCodeテレメトリ（WSL）

WSL上のOpenCode利用統計は、dotfilesリポジトリのsystemd user timerが1分ごとに収集し、tailnet経由でVictoriaMetricsへ送ります。home-infra側では受信経路（`tailscale serve --tcp 8428`）とGrafanaダッシュボードを管理します。

収集側の実体:

- `sotiak/dotfiles`の`nix/hosts/wsl/users/sk/opencode-telemetry.nix`（`writeShellApplication`）
- 同じディレクトリの`home-configuration.nix`にある`opencode-telemetry` service / timer

スクリプトはNixの`runtimeInputs`で`opencode`、`jq`、`curl`を固定するため、プロファイルのPATHが変わっても壊れません。統計は`opencode stats --all --tools --json`（公式の統計API）だけを使い、SQLiteやmodels.jsonは直接読みません。

反映:

```sh
cd ~/repositories/github.com/sotiak/dotfiles
sudo nixos-rebuild switch --flake .#wsl
```

確認:

```sh
systemctl --user list-timers opencode-telemetry.timer
journalctl --user -u opencode-telemetry.service -n 20
curl -fsS http://monitoring-01.tail852c00.ts.net:8428/health
```

送信する値は累計のgaugeです。VictoriaMetricsの`-search.latencyOffset`（既定30秒）により、送信直後の値はクエリに出ないことがあります。30秒ほど待ってからGrafanaを確認してください。

モデル別の内訳は、セッションの`model`と累計トークン・コストをセッション作成日に割り当てます（OpenCodeは日別の内訳を保持していないため）。当日分は翌日に確定し、日別グラフには完了日だけが出ます。累計のモデル別コストは当日分も含みます。

tailnet名を変えた場合は、スクリプトの既定URLを変更するか、serviceに`Environment=OPENCODE_TELEMETRY_URL=...`を追加します。

## SSHができないとき

SSH Agent Forwardingが不安定な場合は、WindowsのSSH Agentを指し直します。

```sh
export SSH_AUTH_SOCK="$HOME/.ssh/agent.sock"
rm -f "$SSH_AUTH_SOCK"
setsid socat UNIX-LISTEN:"$SSH_AUTH_SOCK",fork EXEC:"npiperelay.exe -ei -s //./pipe/openssh-ssh-agent",nofork >/dev/null 2>&1 &
ssh-add -L
```

`ssh-add -L`とNixOSのauthorized keyが一致していても、SSH clientが別のagent socketを見ていれば`Permission denied (publickey)`になります。まず素のSSHを通します。

```sh
ssh -vvv -o IdentityAgent="$SSH_AUTH_SOCK" root@monitoring-01 true
```

`Offering public key`に期待する`ssh-ed25519`が出ない場合は、鍵不一致ではなくclient側のagent参照がずれています。`deploy-rs`も同じsocketを使います。

```sh
export SSH_AUTH_SOCK="$HOME/.ssh/agent.sock"
deploy .#monitoring-01
```
