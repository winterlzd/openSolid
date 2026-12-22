<p align="center">
  <img src="docs/images/opensolid-logo.png" alt="openSolid" height="72" />
  &nbsp;&nbsp;&nbsp;&nbsp;
  <a href="https://github.com/egoist/mygo">
    <img src="https://github.com/user-attachments/assets/c3eee9bc-5f22-4032-95b6-776e8381910a" alt="MyGo!!!!!" height="72" />
  </a>
</p>

<p align="center">
  <a href="README.md">简体中文</a> · <a href="README.en.md">English</a> · <strong>日本語</strong>
</p>

# openSolid

openSolid は、**SolidWorks のスケッチ・フィーチャーツリー・ビューポート操作感**を受け継いだクロスプラットフォームのパラメトリック CAD プロトタイプです。デスクトップ版には **MCP（Model Context Protocol）サーバー** が内蔵されており、AI アシスタントと同じドキュメント上で協調作業ができます。アシスタントに部品を作成させたあと、フィーチャーをダブルクリックして寸法を変更したり、手順を元に戻したり、部品から図面を生成したりできます。

[フランジサンプル](docs/examples/flange.osd) · [MCP 連携とツールリファレンス](desktop/MCP.md) · [実行方法とプロジェクト構成](#実行方法とプロジェクト構成)

## v2.8.0 · 羽根車の窓の材質を変更する

[羽根車](desktop/testdata/advanced/impeller-window.osd)の円形の窓を選び、「评估 → 材质与渲染」で材質を切り替えます。下図では残りの 29 個のボディは同じです。22 種類の材質から選べ、密度が質量計算に反映されます。

![v2.8.0 · 羽根車の窓の材質を変更する](docs/images/impeller-workspace.png)

ホウケイ酸ガラス | グラファイトブラック ABS | 黄銅
--- | --- | ---
![ホウケイ酸ガラス](docs/images/window-glass.jpg) | ![グラファイトブラック ABS](docs/images/window-abs.jpg) | ![黄銅](docs/images/window-brass.jpg)

### スリーブの移動範囲を調べる

[ガイドとスリーブ](desktop/testdata/r5/flanged-slide.osa)を開き、「装配体 → 干涉检查 → 直线行程检查」で Z 軸方向に −100 から +100 mm まで調べます。スライダーで両端の位置（±80 mm）を確認できます。プレビューを閉じると元の位置に戻ります。離散サンプリングでは狭い干渉を見落とす場合があります。

![スリーブの移動範囲を調べる](docs/images/travel-workspace.png)

*操作画面はブラウザーでの操作テスト、材質の比較画像はパッケージ版の WebGL ビューポートで撮影しました。*

## ローカル MCP への接続

[openSolid Desktop](desktop/) を起動し、ウィンドウを開いたままにします。MCP サーバーはアプリ起動時に自動で立ち上がり、終了時に停止します。ターミナルで以下を実行し、`"status":"ok"` が返ることを確認できます。

```bash
curl -fsS http://127.0.0.1:1206/health
```

同じマシン上の MCP クライアントで **Streamable HTTP** を選択し、`http://127.0.0.1:1206/mcp` を指定してください。`mcpServers` 形式の設定ファイルを使う場合は、以下の項目を追加します。

```json
{
  "mcpServers": {
    "openSolid": {
      "url": "http://127.0.0.1:1206/mcp"
    }
  }
}
```

サーバーはローカルループバックアドレスのみをリッスンします。接続されたクライアントはドキュメントの変更やファイル書き込みが可能なため、信頼できるクライアントのみ接続してください。起動前に `OPEN_SOLID_MCP_DISABLED=1` を設定するとサーバーを無効化でき、`OPEN_SOLID_MCP_ADDR=127.0.0.1:1207` でポートを変更できます。

独立した作業用に、クライアントからデスクトップ版の実行ファイルを `--mcp-stdio --profile=text` 付きで起動できます。ウィンドウや待ち受けポートは不要です。Python SDK では `--mcp-http` でローカルサーバーだけを起動できます。どちらも新しい作業領域になるため、終了前に保存してください。左側面図と第一角法を使う場合は `--gb-views` を追加します。[設定例と起動方法](desktop/MCP.md#启动独立建模进程)

## アシスタントにフランジを作らせてみる

接続済みのアシスタントに以下の指示を送るか、[flange.osd](docs/examples/flange.osd) をダウンロードしてデスクトップ版の「ファイル → 開く」から直接確認できます。

> openSolid の `build_part` を使い、新しいタブでフランジを段階的に作成してください（単位: mm）。平面（Top Plane）の原点を中心に、110 × 80 × 12 のベースプレートを作成し、4 本の垂直エッジに R10 のフィレットを付けます。その上に同心円状の 2 段ボスを積み上げます（下段 Ø60・高さ 10、上段 Ø46・高さ 18）。中心に Ø28 の貫通穴を開け、穴ウィザードで四隅に ISO M8 のざぐり貫通穴を 4 つ（中心間距離 84 × 56、原点対称）配置します。完了後、ソリッド数・開いたエッジ数・全高を確認してください。

| ステップ 2 · ベースとフィレット | ステップ 4 · 2 段ボス | ステップ 6 · 中心穴と取付穴 |
| :---: | :---: | :---: |
| ![四隅にフィレットを付けたベースプレート](docs/images/flange-step-2.jpg) | ![ベース上に同心円柱ボスを配置](docs/images/flange-step-4.jpg) | ![中心貫通穴と 4 つのざぐり取付穴](docs/images/flange-step-6.jpg) |

上記 3 枚の画像は MCP の `inspect` ツール（`{"what":"snapshot"}`）で取得したものです。アシスタントは必要なときだけ現在の 3D ビューポートを確認でき、テキスト照会時には生メッシュを送信しません。`{"what":"check"}` でジオメトリ検証、`{"what":"summary"}` でフィーチャー数とバウンディングボックスを確認できます。このサンプルは **6 フィーチャー・1 閉ソリッド・開いたエッジ 0 本・全高 40 mm** です。

**画像を扱わないモデル** は `http://127.0.0.1:1206/mcp?profile=text` に接続できます。`inspect` に `{"what":"summary"}` を渡し、`views` で三面図と厚さ、`section_view` で断面、`pick` で手前の面、`ray` で任意方向の厚さ、`holes` で穴ウィザードの穴位置を調べます。`build_part` に `dryRun:true` を指定して試算できます。[Python 使用例](sdk/python/README.md#numeric-views-and-isolated-previews)。

<details>
<summary>スクリーンショット作成に使用した build_part 引数を表示</summary>

以下の JSON を `build_part` の `arguments` として渡します。`offset` は平面（Top Plane）基準のため、2 つのボスはそれぞれ 12 mm と 22 mm の位置から開始します。中心穴は全高 40 mm を貫通するよう 42 mm カットしています。

```json
{
  "newPart": true,
  "title": "法兰座",
  "mode": "live",
  "ops": [
    {"type": "primitive", "params": {
      "kind": "box", "plane": "top", "width": 110, "height": 80, "depth": 12
    }},
    {"type": "feature", "params": {
      "kind": "fillet", "radius": 10, "edgeFilter": "vertical"
    }},
    {"type": "primitive", "params": {
      "kind": "cylinder", "plane": "top", "offset": 12, "radius": 30, "depth": 10
    }},
    {"type": "primitive", "params": {
      "kind": "cylinder", "plane": "top", "offset": 22, "radius": 23, "depth": 18
    }},
    {"type": "primitive", "params": {
      "kind": "cylinder", "plane": "top", "op": "cut", "radius": 14, "depth": 42
    }},
    {"type": "feature", "params": {
      "kind": "hole", "plane": "top", "offset": 12, "standard": "ISO",
      "size": "M8", "holeType": "counterbore", "through": true,
      "points": [[-42, -28], [42, -28], [42, 28], [-42, 28]]
    }}
  ]
}
```

</details>

### アシスタントの編集を制御する

- **ステップごとの確認** · `build_part` の `live` モードは各ステップでビューポートを更新し、段階的な元に戻す（Undo）にも対応します。途中で失敗しても確定済みの手順は保持されるため、`inspect` で状態を確認してから再開できます。
- **一括コミット** · `mode` を省略すると `atomic` モードになり、いずれかのステップが失敗すると全体をロールバックします。確定済みの変更をまとめて適用したい場合に適しています。
- **手動編集の上書き防止** · 事前に `inspect` でアクティブドキュメントと `revision` を取得し、そのリビジョン番号を `manage_feature` の `update` 呼び出し時に `ifRevision` として渡します。途中でドキュメントを切り替えたりモデルを変更したりした場合、古い書き込みは拒否されます。

MCP では 11 個のツール、3 つの読み取り専用リソース、1 つの組み込みプロンプト（`model_part`）を提供しています。スケッチや参照ジオメトリの操作、面・エッジの照会、アセンブリ管理、図面への寸法記入、ファイルエクスポートも可能です。詳細は [MCP マニュアル](desktop/MCP.md) をご覧ください。

![openSolid Desktop で MCP により作成されたフランジ。左側のフィーチャーツリーに押し出し、フィレット、カット、穴ウィザードが並ぶ](docs/images/flange-workspace.png)

## SolidWorks に準じた操作感

MCP のスケッチレスモデリングでは、アシスタントが直方体や円柱のパラメータを渡すだけで、openSolid が編集可能なスケッチとフィーチャーを自動生成します。フランジサンプルを開き、左側のデザインツリーで **「拉伸3」** をダブルクリックすると上段ボスの深さ（**18 mm**）が表示されます。これを **14 mm** に変更して確定すると、部品の全高は **36 mm** になります。1 回元に戻すと元の高さに戻ります。

| やりたいこと | デスクトップ版の操作 |
| --- | --- |
| スケッチから始める | 基準面または平面を選択してスケッチに入り、`L` で直線、`R` で矩形、`C` で円を描画します。スマート寸法を付けたあと、「フィーチャー」タブで押し出しやカットを行います。 |
| 回転・平行移動・ズーム | マウス中ボタンドラッグで回転、`Ctrl`（macOS は `⌘` も可）＋中ボタンドラッグで平行移動、ホイールでカーソル中心にズームします。中ボタンダブルクリックまたは `F` で画面にフィットします。 |
| 表示方向の切り替え | `Space` でビュー方向メニューを開きます。`Ctrl/⌘ + 7` で等角投影、`Ctrl/⌘ + 8` で選択平面に垂直表示します。 |
| エッジを投影 | エッジを右クリックしてループまたは接線選択を使います。スケッチで面を選び、Ctrl を押しながら穴の縁をクリックすると、そのループだけを変換できます。 |
| ボックス選択 | 左から右へのドラッグで枠内に完全に含まれる要素を選択、右から左へのドラッグで枠に交差する要素を選択します。 |
| クイックコマンド | `S` でカーソル横にショートカットバーを表示、`W` でコマンド検索、`Enter` でフィーチャー確定、`Esc` でプレビューをキャンセルします。 |

`L` で連続線を作成し、ダブルクリックでチェーンを終了します。`A` で接線円弧に切り替えます。設定で画面上の寸法入力を有効にすると、長さを入力し、`Tab` で角度に移り、`Enter` で確定できます。高解像度画面の操作中の負荷軽減も設定から切り替えられます。

既定の側面図は右側面図で、新規図面は第三角法です。設定の「国标习惯」を有効にすると、標準の側面図、スケッチの側面基準平面、`Ctrl/⌘ + 4`、MCP の三面図は左側に変わり、新規図面は第一角法になります。既存の参照と保存済みのビューの向きは維持されます。

### 部品から図面へ

「フィーチャー」タブの「部品から図面を作成」を選ぶか、アシスタントに `drawing` の `create_from_doc` を呼び出させます。下図は同じフランジを A3 用紙・第一角法で標準三面図と等角図として配置し、MCP で中心マークと寸法を追加した例です。

![フランジの A3 図面。正面図・平面図・左側面図・等角図と寸法を含む](docs/images/flange-drawing.png)

モデル変更後は `drawing` の `inspect` で寸法の関連付けを確認できます。`local` 寸法はビューの移動のみに追従するためモデル変更後に再確認が必要ですが、`linked` 寸法は認識されたジオメトリに応じて自動更新されます。

## 実行方法とプロジェクト構成

本ページの MCP・スクリーンショット・ショートカットはすべて **[openSolid Desktop](desktop/README.md)**（macOS / Windows / Linux 対応）に基づいています。Go、mygo、TypeScript、Three.js で構築されており、部品（`.osd`）、アセンブリ（`.osa`）、図面（`.osdrw`）を扱えます。

macOS では Go 1.27.4 と Bun 1.4.x を用意し、リポジトリルートから開発版を起動できます。

```bash
cd desktop
bun install
bun run dev
```

`desktop/` 内で `bun run build` を実行すると macOS アプリをパッケージングできます。Windows 版と Linux 版は [GitHub Actions](.github/workflows/desktop.yml) でビルドされます。

**互換性について** · デスクトップ版では FreeCAD の `.FCStd` 部品形状を読み書きできます。macOS、Windows、Linux では対応する `.sldprt` の閉じたソリッドをオフラインで直接読み込めます。一部の新しいファイルでは幾何拘束と駆動寸法を含む独立スケッチも復元できます。通常の読み込みでは元のソリッドを保持します。ファイルメニューの別のコマンドでは、対応する押し出し、カット、全周回転、円筒根元のフィレットを編集可能な形で再構築できます。パラメーターには推定値が含まれます。元のソリッドとの双方向の差分と形状の数値を検証してから開きます。Windows での `.sldprt` の書き出しと Fusion `.f3d` の変換には各社のアプリが必要で、実機検証は未完了です。[`.sldasm`](desktop/README.md#离线打开-solidworks-装配体) は保存時の位置で部品を固定して開きます。一部の最上位の合致を復元することもできます。`.slddrw` は保存済みプレビューのみ表示でき、`.f3z` は未対応です。対応する部品の再構築と精密な STEP / IGES 交換には OCCT 7.9.3 を利用します。詳しくは[デスクトップ版説明書](desktop/README.md#freecadsolidworks-与-autodesk-fusion-零件交换)をご覧ください。

## ライセンス

openSolid 独自のコードとドキュメントには [MIT ライセンス](LICENSE) が適用されます。OCCT（LGPL 2.1 と OCCT 例外条項）や SLDPRT 読み込みライブラリ（Apache 2.0）を含むサードパーティ製の依存関係と同梱リソースには、それぞれのライセンスと著作権表示が適用されます。
