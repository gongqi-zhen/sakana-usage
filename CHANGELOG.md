# Changelog

このプロジェクトの主な変更点を記録する。形式は [Keep a Changelog](https://keepachangelog.com/ja/1.1.0/) に、バージョンは [Semantic Versioning](https://semver.org/lang/ja/) に従う。

## [Unreleased]

## [0.1.0] - 2026-12-23

### Added

- Sakana Code の `sessions.db` と `.sakana/sessions/*.jsonl` から日別・月別・セッション別の利用量を集計
- 累積トークンの差分計算と、セッション再開時のカウンタリセット検出
- `pricing.default.json` による推定コスト計算
- `--pricing` / `SAKANA_USAGE_PRICING` / `~/.config/sakana-usage/pricing.json` による料金テーブルの差し替え
- `effective_from`、alias、コンテキスト長 tier に対応した料金解決
- `GET /v1/usage` によるサブスクリプション利用枠の表示（`quota` / `summary`）
- `summary` / `daily` / `monthly` / `session` / `quota` / `pricing` / `doctor` コマンド
- `--json` 出力
- `SAKANA_API_KEY`、`~/.sakana/credentials.json`、macOS Keychain からの API キー解決
- GitHub Actions の CI（`go vet` / `go test` / `go build`）
