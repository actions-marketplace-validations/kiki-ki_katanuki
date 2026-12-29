# 📌 katanuki

A CLI that finds and fixes Japanese wording by rules, aware of verb conjugation.

> *言葉のメンテナンスは、板菓子を針でくり抜く縁日の「[型抜き](https://ja.wikipedia.org/wiki/カタヌキ)」のように、息を詰める作業である。*

日本語の言い回しを、決めた規則にそろえるコマンドラインツール。文書を検索、検査、修正する。

```sh
$ katanuki check -e '確認する: 確かめる' docs/
docs/a.md:1:4: fix: 「確認すれ」→「確かめれ」
docs/a.md:3:4: fix: 「確認できる」→「確かめられる」
docs/a.md:5:4: suggest: 「確認する」→「確かめる」。前の語とひとまとまりの可能性がある
```

## 特徴

- 活用に合わせる: 「確認すれば」は「確かめれば」に、「確認できる」は「確かめられる」に直す
- 迷う箇所は直さない: 安全と判断した箇所だけを自動で直し、ほかは候補か、書き手への問いとして示す
- 規則を共有できる: 規則は YAML で書き、ID で上書きしたり外したりできる。人もエージェントも同じ規則を使う

コード、URL、かぎ括弧の中は、書き手の地の文ではないので調べない。

## インストール

```sh
brew install --cask kiki-ki/tap/katanuki
```

[mise](https://mise.jdx.dev/) なら `mise use -g github:kiki-ki/katanuki` で入る。

辞書を含むので、ほかのファイルはなくても動く。

## 使い方

```sh
katanuki check docs/                             # 規則から外れた箇所を示す
katanuki fix docs/                               # 安全な箇所を直し、残りを示す
katanuki find '確認する' docs/                   # 活用も含めて探す
katanuki fix -e '確認する: 確かめる' docs/       # 規則を 1 つだけ使う
katanuki check --changed docs/                   # git で変えた行だけを調べる
pbpaste | katanuki check -                       # 標準入力を調べる
```

指摘の種類は次のとおり。

- `fix`: `katanuki fix` が直す
- `suggest`: 前後を読んで、候補から選ぶ
- `ask`: 書き手しか答えを知らないので、書き足す

CI で使う終了コードなどは、`katanuki --help` で読める。

## 規則の書き方

プロジェクトのルートに `katanuki.yaml` を置く。ない場合は、どの分野にも当てはまる文型だけを集めた [標準の規則](presets/standard.yaml) を使う。

```yaml
version: 1
extends: standard

rules:
  term-login:
    match: サインインする
    replace: ログインする
    except: シングルサインインする
    examples:
      - {from: サインインした, to: ログインした}

  term-progress:
    match: 進捗する
    replace: [はかどる, 順調に進む]

  vague-soon:
    match: 早めに
    ask: いつまでか

  verbose-jikkou:
    match: <action>を実行する
    replace: <action>する

  verbose-jisshi: false
```

`rules` には「ID: 規則」を並べる。`extends` で読み込んだ規則と同じ ID なら上書きし、`false` なら外す。

| 項目 | 内容 |
|---|---|
| `match` | 直したい言い方。リストで複数書ける |
| `replace` | 直した後の言い方。リストにすると候補を示すだけで、自動では直さない |
| `ask` | 書き手への問い。`replace` の代わりに書く |
| `except` | この語の中では、規則を使わない |
| `examples` | 直す前と後の例。`katanuki test` で確かめる |

`<action>` のような穴には、いろいろな語が入る。`replace` に同じ穴を書くと、同じ語が入る。

- `<action>`: 「する」が付く名詞。「調査」「利用」など
- `<noun>`: 名詞
- `<number>`: 数

`extends` には `standard` か、同じ形式のファイルへの相対パスを書く。リストにすると、後に書いたものを優先する。

## エージェントから使う

`katanuki --skill` が、手引きと、そのプロジェクトで有効な規則を出力する。

## 制約

- 意味は判断しない。「参照する」を「見る」にするように文脈で意味が変わる規則は、候補を複数書くか、`check` で確かめてから直す
- 単語の区切りには、組み込みの IPA 辞書を使う。辞書の差し替えや、単語の追加はできない
- 「来る」のような不規則な動詞には、自動では置き換えない
- 自動の修正にも、単語の区切りを誤った結果が混ざりうる。修正後は差分を読む

## 開発

Go が必要。`make build` で `bin/katanuki` ができる。初回は、約 13 MB の辞書をダウンロードする。

`main` に変更が入ると、リリース PR ができるか、更新される。その PR をマージするとリリースされる。

## ライセンス

[MIT](LICENSE)

バイナリには MeCab と IPA 辞書などが入る。それらのライセンス文は、配布するアーカイブの `licenses/` にある。自分でビルドしたバイナリを配るときは、`make licenses` で `bin/licenses/` に集めて添える。
