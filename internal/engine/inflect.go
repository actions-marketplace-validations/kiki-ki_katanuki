package engine

import (
	"slices"
	"strings"

	"github.com/kiki-ki/katanuki/internal/morph"
)

// slot is a column of a conjugation table, named after a word that follows it.
type slot int

const (
	nai   slot = iota // 未然形
	zu                // 未然形 before ず and ぬ
	reru              // 未然形 before れる and せる
	u                 // 未然形 before う and よう
	mai               // before まい
	masu              // 連用形
	ta                // 連用形 before た and て
	ba                // 仮定形
	order             // 命令形
	slots
)

type endings [slots]string

var (
	ichidan = endings{ba: "れ", order: "ろ"}
	suru    = endings{nai: "し", zu: "せ", reru: "さ", u: "し", mai: "し", masu: "し", ta: "し", ba: "すれ", order: "しろ"}

	// godan maps the last letter of a verb to its row of the kana table and its ending before た.
	godan = map[string][2]string{
		"く": {"かきくけこ", "い"}, "ぐ": {"がぎぐげご", "い"}, "す": {"さしすせそ", "し"},
		"つ": {"たちつてと", "っ"}, "ぬ": {"なにぬねの", "ん"}, "ぶ": {"ばびぶべぼ", "ん"},
		"む": {"まみむめも", "ん"}, "る": {"らりるれろ", "っ"}, "う": {"わいうえお", "っ"},
	}

	adjective = map[string]string{
		"基本形": "い", "連用テ接続": "く", "連用タ接続": "かっ", "仮定形": "けれ", "未然ウ接続": "かろ", "ガル接続": "",
	}
)

// conjugate splits a verb into its stem and endings.
func conjugate(verb morph.Token) (stem string, e endings, ok bool) {
	letters := []rune(verb.Base)
	stem, end := string(letters[:len(letters)-1]), string(letters[len(letters)-1])
	switch {
	case verb.Type == "サ変・スル":
		return strings.TrimSuffix(verb.Base, "する"), suru, true
	case verb.Type == "一段":
		return stem, ichidan, true
	case !strings.HasPrefix(verb.Type, "五段") || verb.Type == "五段・ラ行特殊" || verb.Type == "五段・ワ行ウ音便":
		return "", e, false
	}
	row, sound := []rune(godan[end][0]), godan[end][1]
	if verb.Type == "五段・カ行促音便" {
		sound = "っ"
	}
	a, i, e2, o := string(row[0]), string(row[1]), string(row[3]), string(row[4])
	return stem, endings{nai: a, zu: a, reru: a, u: o, mai: end, masu: i, ta: sound, ba: e2, order: e2}, true
}

// slotOf reads the slot from the form of a verb and the word after it.
func slotOf(form string, next morph.Token) (slot, bool) {
	switch {
	case strings.HasPrefix(form, "命令"):
		return order, true
	case form == "仮定形":
		return ba, true
	case strings.HasPrefix(form, "連用"):
		if followsTa(next) {
			return ta, true
		}
		return masu, form == "連用形"
	case form == "未然ウ接続" || next.Surface == "よう" && next.Base == "よう":
		return u, true
	case !strings.HasPrefix(form, "未然"):
		return 0, false
	case next.Sub == "接尾" && slices.Contains([]string{"れる", "られる", "せる", "させる"}, next.Base):
		return reru, true
	case next.Base == "ぬ" || next.Base == "ず" || next.Surface == "ず":
		return zu, true
	case next.Surface == "まい":
		return mai, true
	}
	return nai, true
}

// followsTa reports whether the word attaches to a verb as た and て do.
func followsTa(t morph.Token) bool {
	switch t.POS {
	case "助詞":
		return slices.Contains([]string{"て", "で", "たり", "だり", "たって", "だって"}, t.Surface)
	case "動詞":
		return slices.Contains([]string{"てる", "でる", "てく", "でく", "とく", "どく", "ちゃう", "じゃう", "ちまう", "じまう"}, t.Base)
	}
	return t.Type == "特殊・タ"
}

// setVoice turns た into だ, or back.
func setVoice(s string, voiced bool) string {
	plain, daku := []rune("たてとち"), []rune("だでどじ")
	if !voiced {
		plain, daku = daku, plain
	}
	letters := []rune(s)
	if k := slices.Index(plain, letters[0]); k >= 0 {
		letters[0] = daku[k]
	}
	return string(letters)
}

// inflect puts word into the form that from has before next. The returned tail
// replaces next, because た and れる change with the verb before them.
func inflect(word, from, next morph.Token) (head, tail string, ok bool) {
	tail = next.Surface
	switch {
	case word.POS != from.POS:
		return "", "", false
	case from.Form == "基本形":
		return word.Base, tail, true
	case word.POS == "形容詞":
		ending, known := adjective[from.Form]
		return strings.TrimSuffix(word.Base, "い") + ending, tail, known && word.Type != "不変化型"
	case from.Form == "文語基本形" && next.Surface == "べき":
		if word.Type == "サ変・スル" {
			return strings.TrimSuffix(word.Base, "る"), tail, true
		}
		return word.Base, tail, true
	}
	stem, ends, known := conjugate(word)
	at, readable := slotOf(from.Form, next)
	if !known || !readable {
		return "", "", false
	}
	isGodan := strings.HasPrefix(word.Type, "五段")
	switch at {
	case ta:
		tail = setVoice(tail, isGodan && strings.ContainsAny(word.Base[len(word.Base)-len("む"):], "ぐぬぶむ"))
	case u:
		tail = "よう"
		if isGodan {
			tail = "う"
		}
	case reru:
		tail = strings.TrimPrefix(strings.TrimPrefix(tail, "ら"), "さ")
		if word.Type == "一段" && strings.HasPrefix(tail, "れ") {
			tail = "ら" + tail
		} else if word.Type == "一段" {
			tail = "さ" + tail
		}
	}
	return stem + ends[at], tail, true
}

// potential returns the verb that means "can do" for verb, such as 読める for 読む.
func potential(verb morph.Token) (morph.Token, bool) {
	stem, ends, ok := conjugate(verb)
	p := morph.Token{POS: "動詞", Sub: "自立", Type: "一段"}
	switch verb.Type {
	case "サ変・スル":
		p.Base = stem + "できる"
	case "一段":
		p.Base = stem + "られる"
	default:
		p.Base = stem + ends[ba] + "る"
	}
	return p, ok
}
