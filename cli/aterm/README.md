# aterm

NEC Aterm WX11000T12 の非公式CLI。Python版 `../../scripts/aterm_wx11000t12.py` のGo移植です。
通信仕様は `../../docs/research/aterm-wx11000t12-api-investigation.md` を正本としています（`docs/research/` はgit管理外）。

## ビルド

Go 1.23以上。devShell には `go` が入っており、`CGO_ENABLED=0` で動きます。

```bash
cd cli/aterm
go build .
```

`aterm` バイナリが生成されます。cgoを無効にする場合:

```bash
CGO_ENABLED=0 go build .
```

開発時のチェック:

```bash
go fmt ./...
go vet ./...
go test ./...
go build .
```

## 使い方

```bash
aterm status
aterm devices
aterm support
aterm get PRODUCT_NAME_GET
aterm exec REBOOT_EXE --yes
aterm reboot --yes
aterm web-reboot --dry-run
aterm web-reboot --yes

aterm dhcp list
aterm dhcp add AA:BB:CC:DD:EE:FF 192.168.10.50
aterm dhcp del AA:BB:CC:DD:EE:FF

aterm dns show
aterm dns set 1.1.1.1 1.0.0.1
aterm dns nextdns f7ac4b
aterm dns unset
```

`dns nextdns` はプロファイルIDから `2a07:a8c0::...` / `2a07:a8c1::...` を組み立てます。
`dns unset` は `server` を削除して `noresolv=0` に戻します。

## 環境変数

| 変数 | デフォルト | 用途 |
|---|---|---|
| `ATERM_HOST` | `192.168.10.1` | ルーターのホスト |
| `ATERM_USER` | `admin` | Web UI / Basic認証のユーザー |
| `ATERM_PASSWORD` | なし | Web PW。必要なコマンドでのみ要求 |
| `ATERM_PASSWORD_FILE` | devShell が `/run/secrets/aterm-password` を設定 | パスワードファイルのパス。設定時はこのファイルのみ使用（Go CLIのみ） |

`status` / `devices` / `support` は認証不要です。
`get` / `exec` / `reboot` / `dhcp` / `dns` / `web-reboot` は `ATERM_PASSWORD` または `ATERM_PASSWORD_FILE` が必要です。

このリポジトリの devShell は `ATERM_PASSWORD_FILE=/run/secrets/aterm-password` を設定します（プロジェクトスコープ）。
ホスト側の sops-nix が secret を作ります。`home.sessionVariables` は全シェルに効くので、プロジェクト限定なら devShell の属性を使います。
ホストごとにパスが違う場合は `.env.local`（gitignore 済み）で上書きできます。`.env.local` には秘密を書かず、`ATERM_HOST` などの非秘密の上書きだけを書きます。

`secrets/aterm.yaml` の編集には sops CLI を使えます（age キーまたは PGP キー）。
パスワードを変更するときは `sops edit secrets/aterm.yaml` の後に `direnv reload` してください。

age 秘密鍵はリポジトリ外の `~/.config/sops/age/keys.txt` にあります。バックアップしてください。

### sops-nix と組み合わせる

sops-nix は秘密の値ではなく、復号済みファイルのパスを提供します。
ホスト側で `secrets/aterm.yaml` の `password` を sops-nix の secret にします。

```nix
sops.secrets.aterm-password = {
  sopsFile = .../secrets/aterm.yaml;
  key = "password";
  owner = "sk"; # 自分のユーザー
  mode = "0400";
};
```

このリポジトリの devShell は `pkgs.mkShell` なので、パスはトップレベルの属性で設定します
（`nix/devshells/default.nix`）:

```nix
pkgs.mkShell {
  ATERM_PASSWORD_FILE = "/run/secrets/aterm-password";
  # ...
}
```

`env = { ... }` は `devenv` などの書き方です。`mkShell` ではトップレベルの属性が環境変数になります。
`home.sessionVariables.ATERM_PASSWORD_FILE = ...` は全シェルに効くので、プロジェクトスコープにはなりません。

`ATERM_PASSWORD_FILE` を設定した場合は、そのファイルだけを使います（`ATERM_PASSWORD` へのフォールバックなし）。
ホスト側の sops-nix の復号キーが `secrets/aterm.yaml` の recipient に入っている必要があります。

## Python版との違い

- `web-reboot --yes` の接続切断を成功扱いにしません。exit 1 で「リクエストは送信された可能性がある。`aterm status` で確認」と表示します。
- `web-reboot --yes` はリダイレクトを追いません。3xx は「未確認」として exit 1 にします。
- ログインはリダイレクトを追いません。認証付きAPIは同一ホストへのリダイレクトのみ許可し、cross-hostはエラーにします。
- `support` のJSONはGoのmapによりキーがソートされます。他のJSONは構造体の固定順です。
- `dhcp list` は既知フィールドのみ出力します（`.name`, `.type`, `.index`, `mac`, `.anonymous`, `ip`）。APIが追加フィールドを返しても落とします。
- `devices` も既知フィールドのみ出力します（`mac`, `connected_bssid`, `rssi`, `device_name`, `ip_addr`, `connected_time`, `phymode`）。
- `dhcp del` はMACアドレスの形式検証をしません（Python版と同じ。見つからなければ `DHCP reservation not found`）。
- `--dry-run` はログインしてURLを表示するだけで、再起動リクエストは送りません。
- `web-reboot --dry-run` のURLはセッショントークンを `<stok>` に伏せて表示します（Python版は実トークンを表示していましたが、トークン非出力の要件に合わせて変更）。

## 制約・未検証

- 実機で検証したのは読み取り系のみです: `status`, `devices`, `support`, `dhcp list`, `dns show`, `web-reboot --dry-run`, `get`（`BODY_ERR` を確認）。
- `dns set` / `dns unset` / `dhcp add` / `dhcp del` / `reboot` / `exec` / `web-reboot --yes` は `httptest` のみ。実機の設定変更・再起動は未実行です。
- この機種の認証付き `getparamcmd` は `ERR_CODE=BODY_ERR` を返します。`get` / `exec` の結果はそのまま出力します。
- AtermのLAN設定変更やファームウェア更新で `dnsmasq` セクションが再生成される可能性があります。
- JSONのキー順はPython版と完全一致しません（`support` はソート、`dhcp list` は固定順）。
- クロスコンパイル、マルチプラットフォーム対応、リリース自動化は対象外です。

## テスト

```bash
go test ./...
```

`net/http/httptest` を使い、ログイン、Cookie/stok、Basic認証、KV/デバイス解析、DHCP/DNS、リダイレクト拒否、タイムアウト、`web-reboot` 切断、`--yes` ガード、Kongの引数検証をテストします。

## 参考

- `../../scripts/aterm_wx11000t12.py` — Python版（移植元）
- `../../docs/research/aterm-wx11000t12-api-investigation.md` — API調査
