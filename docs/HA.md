# Home Assistant

## 構成

- PVE VM 100 `homeassistant`（Home Assistant OS）
- LAN: 192.168.10.101、Tailscale: `homeassistant`
- SwitchBot Meter Plusは公式の`switchbot`統合（Bluetooth）で取り込み済み

## 対象エンティティ

- `sensor.rihinkurumu_meter_plus_78a4_temperature`
- `sensor.rihinkurumu_meter_plus_78a4_humidity`
- `sensor.rihinkurumu_meter_plus_78a4_battery`

エンティティIDを変更すると監視VMのスクレイプ設定が壊れるため、デバイス名は変えないでください。

## Prometheus統合

`/config/configuration.yaml`に以下を追加します。既存の`prometheus:`がある場合は統合してください。

```yaml
prometheus:
  filter:
    include_entities:
      - sensor.rihinkurumu_meter_plus_78a4_temperature
      - sensor.rihinkurumu_meter_plus_78a4_humidity
      - sensor.rihinkurumu_meter_plus_78a4_battery
  component_config:
    sensor.rihinkurumu_meter_plus_78a4_temperature:
      override_metric: switchbot_meterplus_1_temperature_celsius
    sensor.rihinkurumu_meter_plus_78a4_humidity:
      override_metric: switchbot_meterplus_1_humidity_percent
    sensor.rihinkurumu_meter_plus_78a4_battery:
      override_metric: switchbot_meterplus_1_battery_percent
```

設定後、Home Assistantを再起動します。

## 長期アクセストークン

1. Home Assistantのプロフィール → セキュリティ → 長期アクセストークン
2. 「トークンを作成」を選び、名前を`monitoring-01`にする
3. 表示されたトークンをコピーする（再表示できない）
4. `secrets/monitoring.yaml`の`HA_TOKEN`に保存する

```sh
sops secrets/monitoring.yaml
```

## 動作確認

HA側でエンドポイントを確認します。

```sh
curl -fsS \
  -H "Authorization: Bearer $HA_TOKEN" \
  http://192.168.10.101:8123/api/prometheus \
  | grep switchbot_meterplus
```

次の3つが出ればOKです。

- `switchbot_meterplus_1_temperature_celsius`
- `switchbot_meterplus_1_humidity_percent`
- `switchbot_meterplus_1_battery_percent`

## 注意

- HAの設定はこのリポジトリでは管理していません。このドキュメントが手順の正です。
- `prometheus`統合はレガシー扱いです。HAのアップデートで挙動が変わる可能性があります。
- HAが停止すると温湿度メトリクスは欠測します。SwitchBotのBluetoothが届かない場合も同様です。
