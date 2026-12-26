# 売却原価と損益を補完する

[English](inventory.md) | **日本語**

下書き仕訳に、売却数量、単位、決済額、手数料を記録します。計算したい金額は `null` にします。記帳済の取得履歴と期首の取得原価を確認し、`config/book.yaml` の `inventory.params.gain_account` に損益科目を設定してください。対応しているほかの配分方法を設定しなければ、先入先出法で原価を配分します。

帳簿フォルダーで次を実行し、候補を確認します。例のパスは、実際の下書きのパスに置き換えてください。

```sh
iris context --task inventory-disposal.inventory --record journals/2026-10/sale.md
iris journal complete journals/2026-10/sale.md
```

`allocations` の原価配分と、売却原価・手数料・損益を含む `proposal` の仕訳全体を確認します。適用するときは、候補の確認で返された `revision` の値を指定します。

```sh
iris journal complete --apply --revision REVISION_FROM_PREVIEW journals/2026-10/sale.md
iris validate
```

ローカル MCP では `complete_journal(path)` で候補を確認し、`apply: true` と返された `revision` を渡して適用します。適用するのは下書きへの変更だけで、記帳や同期は行いません。記帳は別の操作です。記帳する前に、証憑と取得履歴を確認してください。

決済額や手数料が未入力のとき、保有数量が足りないとき、期首の取得原価が分からないときは、エラーになります。空売りと原価ゼロの売却には対応していません。売却代金の代わりに取得原価を使わないでください。[先入先出法とエラーのテスト例](../tests/autocomplete.yaml)、[記録形式](https://irisbooks.io/docs/ja/book-format-reference/#省略できる項目と自動で決まる値)も参照できます。
