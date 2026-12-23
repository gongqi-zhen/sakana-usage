# sakana-usage

> **非公式ツール / Unofficial tool**
>
> このプロジェクトは個人によって開発された非公式のツールです。Sakana AI との提携、承認、後援関係はありません。
> "Sakana AI"、"Sakana Code"、"Fugu"、"Namazu" などの名称は、それぞれの権利者に帰属します。
>
> This is an independent, unofficial project. It is not affiliated with, endorsed by, or sponsored by Sakana AI.

Sakana Code のローカルなセッション記録から、トークン使用量と推定コストを集計し、Sakana API Platform のサブスクリプション利用枠も表示する CLI。

`ccusage` のように、ローカルにある記録を読んで「今日どれだけ使ったか」「どのセッションが重かったか」をコマンドラインで確認するためのツールです。

## 設計の考え方

案C（正となるデータを残し、派生データは再生成する）に沿っています。

- **正となるデータ**: `~/.sakana/sessions.db`、各プロジェクトの `.sakana/sessions/*.jsonl`、そして料金テーブル（JSON）
- **派生データ**: 日別・月別・セッション別の集計と推定コスト。実行のたびに元データから計算する
- 元データは読み取り専用で、このツールは書き換えない
- 単価が変わっても、コードを直さずに料金テーブルを差し替えれば再計算できる
- 将来キャッシュやインデックスを追加する場合も、いつでも元データから作り直せる

## 必要なもの

- macOS または Linux
- Go 1.22 以上（ビルドする場合）
- `sqlite3` コマンド（`~/.sakana/sessions.db` の読み取りに使用。`-json` 出力に対応した SQLite 3.33 以降。macOS には標準で入っています）

## ビルドとインストール

```sh
cd sakana-usage
go build -o sakana-usage .
```

または:

```sh
go install .
```

GitHub に公開した後は、次のようにもインストールできます:

```sh
go install github.com/gongqi-zhen/sakana-usage@latest
```

## 使い方

```sh
# サブスクの利用枠 + 今日 / 直近7日 / 直近30日 / 全期間の概要
./sakana-usage

# 日別の使用量と推定コスト
./sakana-usage daily

# 期間を絞る（両端を含む）
./sakana-usage daily --since 2026-12-01 --until 2026-12-23

# 月別
./sakana-usage monthly

# セッション別（新しい順、既定は20件）
./sakana-usage session --limit 10
./sakana-usage session --limit 0   # すべて表示

# サブスクの利用枠だけ
./sakana-usage quota

# 読み込まれている料金テーブル
./sakana-usage pricing

# データソースや認証の確認
./sakana-usage doctor

# JSON 出力（どのコマンドでも --json を付けられる）
./sakana-usage daily --json
./sakana-usage --json
```

グローバルフラグ:

| フラグ | 説明 |
| --- | --- |
| `--json` | 機械可読な JSON で出力 |
| `--pricing PATH` | 料金テーブルの JSON を指定 |
| `--sakana-home DIR` | Sakana のデータディレクトリ（既定は `$SAKANA_HOME` または `~/.sakana`） |
| `--tz ZONE` | 日付の集計に使うタイムゾーン（既定はローカル時刻） |
| `--base-url URL` | API のベース URL（既定は `$SAKANA_BASE_URL` または `https://api.sakana.ai/v1`） |
| `--no-quota` | quota API を呼ばない |
| `--no-keychain` | macOS Keychain から API キーを読まない |
| `--version` | バージョンを表示 |

## quota API と API キー

`summary` と `quota` は `GET /v1/usage` でサブスクの利用枠（5時間の Window、週の Week、必要なら PAYG 残高）を取得します。

API キーは次の順で探します:

1. 環境変数 `SAKANA_API_KEY`
2. `$SAKANA_HOME/credentials.json` の `credentials["system/api_key"]`
3. macOS Keychain の `sakanacode` / `cred:system/api_key`（`--no-keychain` で無効化）

```sh
export SAKANA_API_KEY='...'
./sakana-usage quota
```

キーが見つからなくても、ローカル使用量の集計は動きます。`--no-quota` を付けると quota API を完全にスキップできます。

## 料金テーブル

デフォルトは `pricing.default.json` に埋め込みで持っています。2026-12-23 時点の公開単価を元にした参考値なので、実際の請求はコンソールで確認してください。

次の順で読み込みます:

1. `--pricing PATH`
2. 環境変数 `SAKANA_USAGE_PRICING`
3. `~/.config/sakana-usage/pricing.json`（`XDG_CONFIG_HOME` があればそちら）
4. 埋め込みのデフォルト

料金テーブルの形式:

```json
{
  "version": 1,
  "currency": "USD",
  "models": [
    {
      "id": "fugu-max-v2.0",
      "aliases": ["fugu-max"],
      "effective_from": "2026-12-15T00:00:00Z",
      "tiers": [
        {
          "input_per_mtok": 1.0,
          "cached_input_per_mtok": 0.10,
          "output_per_mtok": 4.5
        }
      ]
    }
  ]
}
```

- 料金は USD / 100万トークン
- `aliases` は、セッションに記録されたモデル名が別名でも解決できるようにするためのもの
- `effective_from` より前の記録には、その料金を適用しない
- 同じ alias を持つモデルが複数ある場合は、記録時刻以前で最も新しい `effective_from` のものを選ぶ
- `max_input_tokens` を省略すると上限なし。コンテキスト長で単価が変わるモデルは、複数の tier を並べる
- `fugu` のように 2027-01-05 から単価が変わるモデルは、新しい `effective_from` の entry を追加すれば対応できる

`./sakana-usage pricing --json` で、現在読み込まれている設定をそのまま出力できるので、ユーザー設定ファイルの雛形にも使えます。

## 集計の仕組みと注意点

- Sakana Code の `token_usage` イベントはセッション内の累積値（`total_input_tokens` など）を記録している。このツールは前回の値との差分を1回分の使用量として扱う
- セッションを別プロセスで再開すると累積値がリセットされることがあるため、値が減ったら「新しい区間の開始」とみなして、その値を差分として数える
- `cached_input_tokens` は `input_tokens` の一部として扱い、キャッシュ単価で計算する
- コンテキスト長で単価が変わるモデルは、イベントの `context_tokens` を使って tier を選ぶ。1ターン内に複数の API 呼び出しがある場合は近似になる
- `sessions.db` に登録されたセッションのうち、対応する `.sakana/sessions/<id>.jsonl` があるものを集計する
- ローカルの transcript には、API が別枠で返すオーケストレーション用トークンが含まれないことがある。Fugu Ultra を Sakana Code 以外から使った場合の正確なコストは、API のレスポンスやコンソールを確認する
- quota API の利用枠は、Sakana Code の `/usage` と同じエンドポイントを使う。表示は取得時点の情報

## JSON 出力の形

- `summary`: `generated_at`, `timezone`, `pricing_origin`, `quota`, `quota_error`, `quota_skipped`, `periods`
- `daily` / `monthly`: `timezone`, `rows`, `total`, `pricing_origin`
- `session`: `timezone`, `rows`, `pricing_origin`
- `quota`: `fetched_at`, `quota`, `api_key_source`
- `pricing`: `origin`, `config`

## 免責事項・非公式性

- 本ツールは Sakana AI の公式ツールではありません。Sakana AI とは提携・承認・後援関係にありません。
- Sakana API Platform / Sakana Code を利用する場合は、Sakana AI の利用規約・料金・ポリシーに従ってください。
- 本ツールはユーザー自身の API キーを、quota 取得のための Sakana AI の API（`https://api.sakana.ai/v1/usage`）への認証にのみ使用します。それ以外の第三者に API キーを送信したり、このツールが API キーを保存したりすることはありません。
- 本ツールはローカルの `~/.sakana/sessions.db` と各プロジェクトの `.sakana/sessions/*.jsonl` を読み取ります。これらの内容を外部に送信することはありません。
- 表示されるコストや利用枠は推定値・取得時点の情報です。実際の請求額や契約内容は Sakana AI のコンソールで確認してください。
- 本ツールに関する不具合や質問は、このリポジトリの Issues へお願いします。Sakana AI のサポート窓口には問い合わせないでください。
- 本ツールは Sakana AI の公式ドキュメントや公開情報を参照して作られていますが、内容の正確性や将来の仕様変更への追従を保証するものではありません。
- 本ツールは現状のまま提供され、利用によって生じた損害について作者は責任を負いません。

## 制限

- サーバー側の過去の利用履歴を取得する API は使っていません。ローカルのセッション記録を正としています
- `sessions.db` の読み取りに `sqlite3` コマンドが必要です
- 出力は推定値です。特に単価改定直後や、オーケストレーション用トークンが別枠になるモデルでは、コンソールの請求額と一致しないことがあります

## ライセンス

MIT License. 詳細は [LICENSE](LICENSE) を参照。
