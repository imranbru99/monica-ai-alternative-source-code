package app

import (
	"slices"
	"strings"
	"unicode"
)

// fold maps a letter to one form shared by its upper and lower case. It works rune by rune, so a position
// in the folded text is the same position in the original. strings.ToLower does not promise that.
func fold(r rune) rune {
	switch r {
	case '’', '‘', 'ʼ':
		return '\''
	case '\u00a0', '\u202f', '\u2009':
		return ' '
	}
	low := r
	for n := unicode.SimpleFold(r); n != r; n = unicode.SimpleFold(n) {
		low = min(low, n)
	}
	return low
}

func folded(rs []rune) []rune {
	out := make([]rune, len(rs))
	for i, r := range rs {
		out[i] = fold(r)
	}
	return out
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) }

// dense reports scripts that are written without spaces between words.
func dense(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar)
}

// find returns the places of a phrase as whole words, without regard to case, line breaks or kind of apostrophe.
func find(text []rune, phrase string) [][2]int {
	want := folded([]rune(strings.Join(strings.Fields(phrase), " ")))
	if len(want) == 0 {
		return nil
	}
	have, out := folded(text), [][2]int{}
	for i := 0; i < len(have); i++ {
		if i > 0 && isWord(have[i-1]) && isWord(want[0]) && !dense(want[0]) {
			continue
		}
		at, ok := i, true
		for _, w := range want {
			if w == ' ' {
				from := at
				for at < len(have) && unicode.IsSpace(have[at]) {
					at++
				}
				if ok = at > from; !ok {
					break
				}
				continue
			}
			if ok = at < len(have) && have[at] == w; !ok {
				break
			}
			at++
		}
		last := want[len(want)-1]
		if !ok || at < len(have) && isWord(have[at]) && isWord(last) && !dense(last) {
			continue
		}
		out = append(out, [2]int{i, at})
		i = at - 1
	}
	return out
}

func virama(r rune) bool {
	return slices.Contains([]rune{0x94d, 0x9cd, 0xacd, 0xb4d, 0xc4d, 0xd4d}, r)
}

func indic(r rune) bool {
	return unicode.IsLetter(r) && unicode.In(r, unicode.Devanagari, unicode.Bengali, unicode.Gujarati, unicode.Oriya, unicode.Telugu, unicode.Malayalam)
}

func pictograph(r rune) bool {
	return r >= 0x1f000 && r <= 0x1faff || r >= 0x2190 && r <= 0x2bff || slices.Contains([]rune{0xa9, 0xae, 0x203c, 0x2049, 0x2122, 0x2139, 0x3030, 0x303d, 0x3297, 0x3299}, r)
}

// jamo classes: 1 leading, 2 vowel, 3 trailing, 4 syllable without trailing, 5 full syllable
func jamo(r rune) int {
	switch {
	case r >= 0x1100 && r <= 0x115f || r >= 0xa960 && r <= 0xa97c:
		return 1
	case r >= 0x1160 && r <= 0x11a7 || r >= 0xd7b0 && r <= 0xd7c6:
		return 2
	case r >= 0x11a8 && r <= 0x11ff || r >= 0xd7cb && r <= 0xd7fb:
		return 3
	case r >= 0xac00 && r <= 0xd7a3:
		if (r-0xac00)%28 == 0 {
			return 4
		}
		return 5
	}
	return 0
}

// glyphs splits text into the characters a reader sees: a flag, a family or a letter with its accents is one.
func glyphs(s string) []string {
	rs, out, from := []rune(s), []string{}, 0
	flags, pict, link := 0, false, false
	for i, r := range rs {
		if i == 0 {
			pict = pictograph(r)
			if r >= 0x1f1e6 && r <= 0x1f1ff {
				flags = 1
			}
			continue
		}
		p, joined := rs[i-1], false
		a, b := jamo(p), jamo(r)
		flag := r >= 0x1f1e6 && r <= 0x1f1ff
		switch {
		case p == '\r' && r == '\n':
			joined = true
		case unicode.IsControl(p) || unicode.IsControl(r):
		case unicode.IsMark(r), r == 0x200d, r == 0x200c, r >= 0x1f3fb && r <= 0x1f3ff, r >= 0xe0020 && r <= 0xe007f, r == 0xff9e, r == 0xff9f:
			joined = true
		case p == 0x200d && pict && pictograph(r):
			joined = true
		case flag && flags%2 == 1:
			joined = true
		case link && indic(r):
			joined = true
		case a == 1 && (b == 1 || b == 2 || b == 4 || b == 5), (a == 2 || a == 4) && (b == 2 || b == 3), (a == 3 || a == 5) && b == 3:
			joined = true
		}
		if !joined {
			out, from = append(out, string(rs[from:i])), i
			pict = pictograph(r)
		}
		if flag {
			flags++
		} else {
			flags = 0
		}
		link = virama(r) || link && joined && (unicode.IsMark(r) || r == 0x200d) && r != 0x200c
	}
	if len(rs) > 0 {
		out = append(out, string(rs[from:]))
	}
	return out
}

// Characters counts what a reader would count.
func Characters(s string) int { return len(glyphs(s)) }

// Words counts words. In scripts without spaces every character counts as one.
func Words(s string) int {
	n, in := 0, false
	rs := []rune(s)
	for i, r := range rs {
		switch {
		case dense(r) && unicode.IsLetter(r):
			n++
			in = false
		case isWord(r):
			if !in {
				n++
			}
			in = true
		case in && i+1 < len(rs) && isWord(rs[i+1]) && strings.ContainsRune("'’-.,:@/&", r): // it's, on-site, 10.30
		default:
			in = false
		}
	}
	return n
}

func measure(unit, s string) int {
	if unit == "characters" {
		return Characters(s)
	}
	return Words(s)
}

var shortForms = map[string]bool{"dr": true, "mr": true, "mrs": true, "ms": true, "prof": true, "st": true, "no": true, "nr": true, "vs": true, "e.g": true, "i.e": true, "approx": true, "z.b": true, "bzw": true, "ca": true, "inc": true, "ltd": true, "sr": true, "sra": true, "mme": true, "m": true}

// sentences returns the places of sentences. A line break always ends one.
func sentences(rs []rune) [][2]int {
	out, from := [][2]int{}, 0
	add := func(to int) {
		a, b := from, to
		for a < b && unicode.IsSpace(rs[a]) {
			a++
		}
		for b > a && unicode.IsSpace(rs[b-1]) {
			b--
		}
		if a < b {
			out = append(out, [2]int{a, b})
		}
		from = to
	}
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if r == '\n' {
			add(i)
			continue
		}
		if !strings.ContainsRune(".!?…。！？।؟", r) {
			continue
		}
		j := i + 1
		for j < len(rs) && strings.ContainsRune(".!?…。！？\"”’»)", rs[j]) {
			j++
		}
		if j < len(rs) && !unicode.IsSpace(rs[j]) && !strings.ContainsRune("。！？", r) {
			continue
		}
		if r == '.' && j == i+1 && j < len(rs) {
			k := i
			for k > from && !unicode.IsSpace(rs[k-1]) {
				k--
			}
			w := strings.Trim(strings.ToLower(string(rs[k:i])), "(\"“„«")
			if shortForms[w] || len([]rune(w)) == 1 && unicode.IsUpper(rs[i-1]) || w != "" && strings.Trim(w, "0123456789") == "" && k == from {
				continue
			}
			// a lower-case letter after the point is not a new sentence
			n := j
			for n < len(rs) && unicode.IsSpace(rs[n]) && rs[n] != '\n' {
				n++
			}
			if n < len(rs) && unicode.IsLower(rs[n]) {
				continue
			}
		}
		add(j)
		i = j - 1
	}
	add(len(rs))
	return out
}

// tidy brings text from a form into one shape.
func tidy(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(strings.ToValidUTF8(s, "�"), "\r\n", "\n"), "\r", "\n")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return -1 // also removes marks that turn the reading direction and could hide text
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// oneLine is for titles, names and mail headers.
func oneLine(s string) string { return strings.Join(strings.Fields(tidy(s)), " ") }

// tokens cuts text into words, spaces and single signs, for comparison.
func tokens(s string) []string {
	out, rs := []string{}, []rune(s)
	kind := func(r rune) int {
		switch {
		case r == '\n':
			return 0
		case unicode.IsSpace(r):
			return 1
		case isWord(r) && !dense(r):
			return 2
		}
		return 0
	}
	for i := 0; i < len(rs); {
		j, k := i+1, kind(rs[i])
		for k > 0 && j < len(rs) && kind(rs[j]) == k {
			j++
		}
		for j < len(rs) && unicode.IsMark(rs[j]) {
			j++
		}
		out, i = append(out, string(rs[i:j])), j
	}
	return out
}

// Change is a run of text that stayed, came or went.
type Change struct {
	Op   int // 0 same, 1 added, -1 removed
	Text string
}

// compare shows what changed between two texts, word by word, or line by line when they are very long.
func compare(a, b string) []Change {
	x, y := tokens(a), tokens(b)
	head := 0
	for head < len(x) && head < len(y) && x[head] == y[head] {
		head++
	}
	tail := 0
	for tail < len(x)-head && tail < len(y)-head && x[len(x)-1-tail] == y[len(y)-1-tail] {
		tail++
	}
	out := []Change{}
	add := func(op int, t string) {
		if t == "" {
			return
		}
		if n := len(out); n > 0 && out[n-1].Op == op {
			out[n-1].Text += t
			return
		}
		out = append(out, Change{op, t})
	}
	add(0, strings.Join(x[:head], ""))
	p, q := x[head:len(x)-tail], y[head:len(y)-tail]
	if len(p)*len(q) > 4_000_000 {
		add(-1, strings.Join(p, ""))
		add(1, strings.Join(q, ""))
	} else {
		w := len(q) + 1
		t := make([]int32, (len(p)+1)*w)
		for i := len(p) - 1; i >= 0; i-- {
			for j := len(q) - 1; j >= 0; j-- {
				if p[i] == q[j] {
					t[i*w+j] = t[(i+1)*w+j+1] + 1
				} else {
					t[i*w+j] = max(t[(i+1)*w+j], t[i*w+j+1])
				}
			}
		}
		i, j := 0, 0
		for i < len(p) || j < len(q) {
			switch {
			case i < len(p) && j < len(q) && p[i] == q[j]:
				add(0, p[i])
				i, j = i+1, j+1
			case i < len(p) && (j == len(q) || t[(i+1)*w+j] >= t[i*w+j+1]):
				add(-1, p[i])
				i++
			default:
				add(1, q[j])
				j++
			}
		}
	}
	add(0, strings.Join(x[len(x)-tail:], ""))
	return out
}

// Edit is one replacement with enough text around it to find its place again.
type Edit struct {
	At                       int // runes
	Before, After, Pre, Post string
}

const around = 24

// edits turns a rewritten text into separate changes, so that each can be accepted on its own.
func edits(a, b string) []Edit {
	cs := compare(a, b)
	// one or two words between two changes belong to them: half of such an edit makes no sense
	type hunk struct {
		at            int
		before, after string
	}
	hs, at, gap := []hunk{}, 0, ""
	open := false
	for _, c := range cs {
		if c.Op == 0 {
			gap += c.Text
			at += len([]rune(c.Text))
			if Words(gap) > 2 || strings.ContainsAny(gap, ".!?。\n") && strings.TrimSpace(gap) != "" {
				open = false
			}
			continue
		}
		if !open {
			hs, open = append(hs, hunk{at: at}), true
		} else {
			h := &hs[len(hs)-1]
			h.before, h.after = h.before+gap, h.after+gap
		}
		gap = ""
		h := &hs[len(hs)-1]
		if c.Op < 0 {
			h.before += c.Text
			at += len([]rune(c.Text))
		} else {
			h.after += c.Text
		}
	}
	rs, out := []rune(a), []Edit{}
	for i, h := range hs {
		end := h.at + len([]rune(h.before))
		lo, hi := max(0, h.at-around), min(len(rs), end+around)
		if i > 0 {
			lo = max(lo, hs[i-1].at+len([]rune(hs[i-1].before)))
		}
		if i+1 < len(hs) {
			hi = min(hi, hs[i+1].at)
		}
		out = append(out, Edit{At: h.at, Before: h.before, After: h.after, Pre: string(rs[lo:h.at]), Post: string(rs[end:hi])})
	}
	return out
}

// place finds where an edit belongs in the text as it is now, or -1 when the text around it changed.
func (e Edit) place(text string) int {
	rs, pre, want := []rune(text), []rune(e.Pre), []rune(e.Pre+e.Before+e.Post)
	fits := func(i int) bool { return i >= 0 && i+len(want) <= len(rs) && slices.Equal(rs[i:i+len(want)], want) }
	if len(want) == 0 {
		if len(rs) == 0 {
			return 0
		}
		return -1
	}
	if fits(e.At - len(pre)) {
		return e.At
	}
	at := -1
	for i := 0; i+len(want) <= len(rs); i++ {
		if fits(i) {
			if at >= 0 {
				return -1 // two places look the same
			}
			at = i + len(pre)
		}
	}
	return at
}

func (e Edit) apply(text string) (string, int) {
	at := e.place(text)
	if at < 0 {
		return text, -1
	}
	rs := []rune(text)
	return string(rs[:at]) + e.After + string(rs[at+len([]rune(e.Before)):]), at
}
