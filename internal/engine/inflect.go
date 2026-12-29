package engine

import (
	"slices"
	"strings"

	"github.com/kiki-ki/katanuki/internal/morph"
)

// godan lists the endings of a godan verb: 未然, 連用, 連用タ接続, 仮定 and 命令, 未然ウ接続.
var godan = map[string][5]string{
	"く": {"か", "き", "い", "け", "こ"}, "ぐ": {"が", "ぎ", "い", "げ", "ご"}, "す": {"さ", "し", "し", "せ", "そ"},
	"つ": {"た", "ち", "っ", "て", "と"}, "ぬ": {"な", "に", "ん", "ね", "の"}, "ぶ": {"ば", "び", "ん", "べ", "ぼ"},
	"む": {"ま", "み", "ん", "め", "も"}, "る": {"ら", "り", "っ", "れ", "ろ"}, "う": {"わ", "い", "っ", "え", "お"},
}

var adjective = map[string]string{
	"基本形": "い", "連用テ接続": "く", "連用タ接続": "かっ", "仮定形": "けれ", "未然ウ接続": "かろ", "ガル接続": "",
}

func splitEnd(s string) (string, string) {
	r := []rune(s)
	return string(r[:len(r)-1]), string(r[len(r)-1])
}

// followsTa reports whether the word attaches to 連用タ接続, as た and て do.
func followsTa(t morph.Token) bool {
	return t.Type == "特殊・タ" ||
		t.POS == "助詞" && slices.Contains([]string{"て", "で", "たり", "だり"}, t.Surface) ||
		t.POS == "動詞" && (t.Base == "てる" || t.Base == "でる")
}

func setVoice(s string, voiced bool) string {
	pairs := []string{"た", "だ", "て", "で"}
	for i := 0; i < len(pairs); i += 2 {
		plain, daku := pairs[i], pairs[i+1]
		if rest, ok := strings.CutPrefix(s, plain); ok && voiced {
			return daku + rest
		}
		if rest, ok := strings.CutPrefix(s, daku); ok && !voiced {
			return plain + rest
		}
	}
	return s
}

// inflect puts word into the form that from has before next. The returned tail
// replaces next, because た and れる change with the verb before them.
func inflect(word, from, next morph.Token) (head, tail string, ok bool) {
	stem, end := splitEnd(word.Base)
	tail = next.Surface
	form := from.Form
	if form == "基本形" {
		return word.Base, tail, word.POS == from.POS
	}
	if form == "文語基本形" && next.Surface == "べき" && word.POS == "動詞" {
		if word.Type == "サ変・スル" {
			return strings.TrimSuffix(word.Base, "る"), tail, true
		}
		return word.Base, tail, true
	}
	if word.POS == "形容詞" || from.POS == "形容詞" {
		ending, known := adjective[form]
		return stem + ending, tail, known && word.POS == from.POS && word.Type != "不変化型"
	}

	ta := strings.HasPrefix(form, "連用") && followsTa(next)
	voice := next.POS == "動詞" && next.Sub == "接尾" && strings.HasPrefix(form, "未然") &&
		slices.Contains([]string{"れる", "られる", "せる", "させる"}, next.Base)
	short := strings.TrimPrefix(strings.TrimPrefix(tail, "ら"), "さ")
	volition := form == "未然ウ接続"
	command := strings.HasPrefix(form, "命令")
	if !slices.Contains([]string{"未然形", "未然ウ接続", "未然ヌ接続", "未然レル接続", "連用形", "連用タ接続", "仮定形"}, form) && !command {
		return "", "", false
	}

	switch {
	case word.Type == "五段・カ行促音便" && ta:
		return stem + "っ", setVoice(tail, false), true
	case strings.HasPrefix(word.Type, "五段") && word.Type != "五段・ラ行特殊" && word.Type != "五段・ワ行ウ音便":
		g := godan[end]
		switch {
		case voice:
			return stem + g[0], short, true
		case ta:
			return stem + g[2], setVoice(tail, strings.Contains("ぐぬぶむ", end)), true
		case form == "連用形":
			return stem + g[1], tail, true
		case volition || next.Surface == "よう" && next.Base == "よう":
			return stem + g[4], "う", true
		case form == "仮定形" || command:
			return stem + g[3], tail, true
		}
		return stem + g[0], tail, true
	case word.Type == "一段":
		switch {
		case voice && strings.HasPrefix(short, "れ"):
			return stem, "ら" + short, true
		case voice:
			return stem, "さ" + short, true
		case volition:
			return stem, "よう", true
		case ta:
			return stem, setVoice(tail, false), true
		case form == "仮定形":
			return stem + "れ", tail, true
		case command:
			return stem + "ろ", tail, true
		}
		return stem, tail, true
	case word.Type == "サ変・スル":
		stem = strings.TrimSuffix(word.Base, "する")
		switch {
		case voice:
			return stem + "さ", short, true
		case volition:
			return stem + "し", "よう", true
		case ta:
			return stem + "し", setVoice(tail, false), true
		case form == "仮定形":
			return stem + "すれ", tail, true
		case command:
			return stem + "しろ", tail, true
		case next.Base == "ぬ" || next.Base == "ず" || next.Surface == "ず":
			return stem + "せ", tail, true
		}
		return stem + "し", tail, true
	}
	return "", "", false
}

// potential returns the verb that means "can do" for word, such as 読める for 読む.
func potential(word morph.Token) (morph.Token, bool) {
	stem, end := splitEnd(word.Base)
	p := morph.Token{POS: "動詞", Sub: "自立", Type: "一段"}
	switch {
	case word.Type == "サ変・スル":
		p.Base = strings.TrimSuffix(word.Base, "する") + "できる"
	case word.Type == "一段":
		p.Base = stem + "られる"
	case strings.HasPrefix(word.Type, "五段") && word.Type != "五段・ラ行特殊":
		p.Base = stem + godan[end][3] + "る"
	default:
		return p, false
	}
	return p, true
}
