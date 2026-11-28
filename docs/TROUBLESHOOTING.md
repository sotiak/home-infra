# Troubleshooting

## SSH / deploy-rsが通らない

npiperelayでWindowsのSSH Agentを使います。

```sh
export SSH_AUTH_SOCK="$HOME/.ssh/agent.sock"
rm -f "$SSH_AUTH_SOCK"
setsid socat UNIX-LISTEN:"$SSH_AUTH_SOCK",fork EXEC:"npiperelay.exe -ei -s //./pipe/openssh-ssh-agent",nofork >/dev/null 2>&1 &
ssh-add -L
```

`ssh-add -L`とNixOSのauthorized keyが一致していても、SSH clientが別のagent socketを見ていれば`Permission denied (publickey)`になります。まず素のSSHを同じsocketで通し、その後に`deploy`へ進みます。

```sh
ssh -vvv -o IdentityAgent="$SSH_AUTH_SOCK" root@monitoring-01 true
```

`Offering public key`の行に期待する`ssh-ed25519`が出ない場合は、鍵不一致ではなくclient側のagent参照がずれています。`deploy`も同じsocketに固定します。

tailnetポリシーにより`ssh monitoring-01`（`sk`ユーザー）は拒否されます。監視VMを直接操作するときは`root@monitoring-01`を使ってください。

```sh
export SSH_AUTH_SOCK="$HOME/.ssh/agent.sock"
deploy .#monitoring-01
```

## 初回デプロイでGrafana / VictoriaMetricsが起動しない

監視VMのSSHホスト鍵がsopsのage recipientに追加されていない可能性があります。

1. VMのホスト鍵を確認する

   ```sh
   ssh root@monitoring-01 cat /etc/ssh/ssh_host_ed25519_key.pub | ssh-to-age
   ```

2. `.sops.yaml`の`secrets/monitoring.yaml`ルールに`age: age1...`を追加する
3. `sops updatekeys secrets/monitoring.yaml`
4. `deploy .#monitoring-01`

ログはVM上で確認します。

```sh
ssh root@monitoring-01 journalctl -u sops-install-secrets -u victoriametrics -u grafana -n 100
```

## HAのメトリクスが取れない

1. HA側でトークン付きのエンドポイントを確認する

   ```sh
   curl -fsS \
     -H "Authorization: Bearer $HA_TOKEN" \
     http://192.168.10.101:8123/api/prometheus \
     | grep switchbot_meterplus
   ```

2. 監視VMからHAに到達できるか確認する

   ```sh
   ssh root@monitoring-01 \
     "curl -fsS -H 'Authorization: Bearer $HA_TOKEN' http://192.168.10.101:8123/api/prometheus | head"
   ```

3. VictoriaMetricsのスクレイプ状態を確認する

   ```sh
   ssh root@monitoring-01 \
     "curl -fsS 'http://127.0.0.1:8428/api/v1/query?query=up{job=\"homeassistant\"}'"
   ```

4. HAの`prometheus:`設定を変更したら、HAを再起動したか確認する

## OpenCodeのメトリクスがGrafanaに出ない

1. WSLでtimerとログを確認する

   ```sh
   systemctl --user list-timers opencode-telemetry.timer
   journalctl --user -u opencode-telemetry.service -n 50
   ```

2. 手動で実行して終了コードを見る

   ```sh
   opencode-telemetry
   echo $?
   ```

   `opencode-telemetry`はhome-managerのプロファイルに入ります。PATHに無い場合は`/etc/profiles/per-user/sk/bin/opencode-telemetry`を直接実行します。

3. WSLから受信口に到達できるか確認する

   ```sh
   curl -fsS http://monitoring-01.tail852c00.ts.net:8428/health
   ```

   失敗する場合は、VM側で`tailscale serve status`に`tcp://...:8428`があるか確認します。無ければ`systemctl restart tailscale-serve`を実行します。

4. VMからメトリクスを確認する

   ```sh
   ssh root@monitoring-01 \
     "curl -fsS 'http://127.0.0.1:8428/api/v1/query?query=opencode_sessions'"
   ```

   送信直後はVictoriaMetricsの`-search.latencyOffset`（既定30秒）で見えないことがあります。30秒以上待ってから再実行してください。

5. ダッシュボードのstatパネルはinstantクエリです。値が`No data`の場合は、メトリクス名とGrafanaのデータソース（`VictoriaMetrics` / uid `victoriametrics`）を確認します。

6. モデル別パネルだけが出ない場合

   ```sh
   opencode stats --all --models --tools --json | jq '{models:(.models|length), tools:.tools.mode}'
   ssh root@monitoring-01 \
     "curl -fsS 'http://127.0.0.1:8428/api/v1/query?query=opencode_model_cost_usd_total'"
   ```

   モデル別は公式統計APIの`models`配列から作ります。OpenCodeがコストを記録しない期間はAPIが0を返すため、ダッシュボードも0のままです。日別のモデル別内訳はAPIが返さないため表示しません。

7. ツール失敗の内訳を見る

   `opencode_tool_failed_by_tool_total`が入っているか確認します。

   ```sh
   ssh root@monitoring-01 \
     "curl -fsS 'http://127.0.0.1:8428/api/v1/query?query=opencode_tool_failed_by_tool_total'"
   ```

   空の場合は、WSL側で`opencode stats --all --tools --json | jq '.tools'`を実行し、`mode`が`detail`で`usage`が返るか確認します。エラーメッセージは統計APIに含まれないため取得しません。

## tailnetから8428に接続できない

`tailscale serve`のTCP公開は、VM上の`tailscale-serve.service`が設定します。

```sh
ssh root@monitoring-01 \
  "tailscale serve status; systemctl status tailscale-serve --no-pager"
```

`tcp://monitoring-01.tail852c00.ts.net:8428`が無い場合は、サービスを再起動します。

```sh
ssh root@monitoring-01 "systemctl restart tailscale-serve"
```

## ディスクの再インストール

`nixos-anywhere`は`disko`で`/dev/sda`を初期化します。VM 101を再作成する場合は、[docs/PVE.md](PVE.md)の手順からやり直してください。
