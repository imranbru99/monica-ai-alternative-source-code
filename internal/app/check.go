package app

import (
	"fmt"
	"html/template"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Block is one movable part of a piece.
type Block struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	About    string `json:"about"`
	Text     string `json:"text"`
	ByPerson bool   `json:"by_person"`
	Rev      int64  `json:"rev"`
}

// Fact may be used in the text.
type Fact struct {
	ID     int64  `json:"id"`
	Text   string `json:"text"`
	Source string `json:"source"`
}

// Version is the piece for one channel.
type Version struct {
	Channel  string `json:"channel"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Origin   string `json:"origin"`
	Basis    string `json:"basis"`
	ByPerson bool   `json:"by_person"`
	Rev      int64  `json:"rev"`
}

// Doc is everything a piece consists of at one moment.
type Doc struct {
	Title    string            `json:"title"`
	Reader   string            `json:"reader"`
	Goal     string            `json:"goal"`
	Avoid    string            `json:"avoid"`
	Message  string            `json:"message"`
	Lang     string            `json:"lang"`
	OutOn    string            `json:"out_on"`
	Facts    []Fact            `json:"facts"`
	Blocks   []Block           `json:"blocks"`
	Versions []Version         `json:"versions"`
	Parts    map[string]string `json:"parts"`
}

// Rule is one line of the house style.
type Rule struct {
	Name, Kind, Words, Instead, Why, Channel string
	Most                                     int
	Must                                     bool
}

// House is what a workspace expects of every text.
type House struct {
	Rules []Rule
	Known string // names that are always right
	Sizes map[string]Channel
}

// Finding points at an exact place and says why.
type Finding struct {
	N                      int    `json:"n"`
	Kind                   string `json:"kind"`
	Must                   bool   `json:"must"`
	Quote                  string `json:"quote"`
	Why                    string `json:"why"`
	Instead                string `json:"instead,omitempty"`
	Block                  int64  `json:"block,omitempty"`
	From                   int    `json:"from"` // characters (code points) in the text as shown, with parts filled in
	To                     int    `json:"to"`
	Raw                    int    `json:"-"` // place in the stored text, or -1
	Rule                   string `json:"rule,omitempty"`
	hidden, whole, inParts bool
}

// Seg is a run of text that comes from the author, from a reusable part, or from a part that is missing.
type Seg struct {
	Text, Part, Problem string
	Raw                 int
}

var partMark = regexp.MustCompile(`\[\[([^\[\]\n]{1,80})\]\]`)

func partKey(name string) string {
	return string(folded([]rune(strings.Join(strings.Fields(name), " "))))
}

// segments fills in reusable parts. A part inside itself is not followed.
func segments(text string, parts map[string]string) []Seg {
	out := []Seg{}
	var walk func(t, inside string, open []string)
	walk = func(t, inside string, open []string) {
		at, raw := 0, 0
		put := func(s string) {
			if s == "" {
				return
			}
			g := Seg{Text: s, Part: inside, Raw: raw}
			if inside != "" {
				g.Raw = -1
			}
			out = append(out, g)
			raw += len([]rune(s))
		}
		for _, m := range partMark.FindAllStringSubmatchIndex(t, -1) {
			put(t[at:m[0]])
			name, whole := t[m[2]:m[3]], t[m[0]:m[1]]
			k := partKey(name)
			body, ok := parts[k]
			outer := inside
			if outer == "" {
				outer = strings.TrimSpace(name)
			}
			switch {
			case !ok:
				out = append(out, Seg{Text: whole, Part: outer, Problem: "There is no reusable part called “" + strings.TrimSpace(name) + "”.", Raw: -1})
			case slices.Contains(open, k) || len(open) > 8 || len(out) > 2000:
				out = append(out, Seg{Text: whole, Part: outer, Problem: "The part “" + strings.TrimSpace(name) + "” contains itself.", Raw: -1})
			default:
				walk(body, outer, append(slices.Clone(open), k))
			}
			raw += len([]rune(whole))
			at = m[1]
		}
		put(t[at:])
	}
	walk(text, "", nil)
	return out
}

func joined(segs []Seg) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteString(s.Text)
	}
	return b.String()
}

func fill(text string, parts map[string]string) string { return joined(segments(text, parts)) }

func list(s string) []string {
	out := []string{}
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' || r == ';' }) {
		if w = strings.TrimSpace(w); w != "" {
			out = append(out, w)
		}
	}
	return out
}

func avoidLines(s string) []string {
	out := []string{}
	for _, l := range strings.Split(s, "\n") {
		if l = strings.Trim(strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "-*•")), `"“”`); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// Ask lists what must not be said but is too long to be found word for word. A person has to look for it.
func (d *Doc) Ask() []string {
	out := []string{}
	for _, l := range avoidLines(d.Avoid) {
		if Words(l) > 5 {
			out = append(out, l)
		}
	}
	return out
}

type number struct {
	from, to  int
	val, sign string
}

const currency = "€$£¥₹৳₩₽₺฿₫₴₪"

// numbers reads figures in any script. 1,200 and 1.200 and 1200 are the same, and so are 2.50 and 2,5.
func numbers(rs []rune) []number {
	out := []number{}
	digit := func(i int) bool { return i >= 0 && i < len(rs) && unicode.IsDigit(rs[i]) }
	for i := 0; i < len(rs); i++ {
		if !digit(i) || i > 0 && unicode.IsLetter(rs[i-1]) && !dense(rs[i-1]) {
			if digit(i) { // A4, B2B: part of a word
				for i+1 < len(rs) && isWord(rs[i+1]) {
					i++
				}
			}
			continue
		}
		j := i + 1
		for j < len(rs) && (digit(j) || strings.ContainsRune(".,:'’\u00a0\u202f\u2009٫٬", rs[j]) && digit(j+1)) {
			j++
		}
		var b strings.Builder
		for _, r := range rs[i:j] {
			switch {
			case unicode.IsDigit(r):
				b.WriteByte(byte('0' + digitValue(r)))
			case r == '٫':
				b.WriteByte('.')
			case r == '.' || r == ',' || r == ':':
				b.WriteRune(r)
			}
		}
		n := number{from: i, to: j, val: normal(b.String())}
		before, after := i-1, j
		if before >= 0 && unicode.IsSpace(rs[before]) && rs[before] != '\n' {
			before--
		}
		if after < len(rs) && unicode.IsSpace(rs[after]) && rs[after] != '\n' {
			after++
		}
		rest := strings.ToLower(string(rs[after:min(len(rs), after+8)]))
		switch {
		case after < len(rs) && (rs[after] == '%' || rs[after] == '٪') || strings.HasPrefix(rest, "percent") || strings.HasPrefix(rest, "per cent") || strings.HasPrefix(rest, "prozent"):
			n.sign = "%"
		case i > 0 && strings.ContainsRune(currency, rs[i-1]):
			n.sign = string(rs[i-1])
		case before >= 0 && strings.ContainsRune(currency, rs[before]):
			n.sign = string(rs[before])
		case after < len(rs) && strings.ContainsRune(currency, rs[after]):
			n.sign = string(rs[after])
		}
		out = append(out, n)
		i = j - 1
	}
	return out
}

func digitValue(r rune) int {
	for _, t := range unicode.Nd.R16 {
		if r >= rune(t.Lo) && r <= rune(t.Hi) {
			return int(r-rune(t.Lo)) % 10
		}
	}
	for _, t := range unicode.Nd.R32 {
		if r >= rune(t.Lo) && r <= rune(t.Hi) {
			return int(r-rune(t.Lo)) % 10
		}
	}
	return 0
}

var grouped = regexp.MustCompile(`^\d{1,3}([.,]\d{3})+$`)

func normal(s string) string {
	if strings.Contains(s, ":") || strings.Count(s, ".") > 1 && !grouped.MatchString(s) {
		return s // a time or a date
	}
	if grouped.MatchString(s) {
		return strings.NewReplacer(".", "", ",", "").Replace(s)
	}
	if i := strings.LastIndexAny(s, ".,"); i >= 0 {
		whole, part := strings.NewReplacer(".", "", ",", "").Replace(s[:i]), strings.TrimRight(s[i+1:], "0")
		if part == "" {
			return whole
		}
		return whole + "." + part
	}
	return s
}

var quoteEnd = map[rune]string{'“': "”", '„': "“”", '«': "»", '»': "«", '"': "\"", '「': "」", '‹': "›"}

func quotations(rs []rune) [][2]int {
	out := [][2]int{}
	for i := 0; i < len(rs); i++ {
		ends, ok := quoteEnd[rs[i]]
		if !ok || rs[i] == '"' && i > 0 && unicode.IsDigit(rs[i-1]) {
			continue
		}
		for j := i + 1; j < len(rs) && rs[j] != '\n'; j++ {
			if strings.ContainsRune(ends, rs[j]) {
				if j > i+1 {
					out = append(out, [2]int{i, j + 1})
				}
				i = j
				break
			}
		}
	}
	return out
}

// plain reduces a text to its words, to compare quotations.
func plain(s string) string {
	var b strings.Builder
	gap := false
	for _, r := range s {
		if isWord(r) {
			if gap && b.Len() > 0 {
				b.WriteByte(' ')
			}
			gap = false
			b.WriteRune(fold(r))
		} else if r != '\'' && r != '’' {
			gap = true
		}
	}
	return b.String()
}

func holds(all, part string) bool { return part == "" || strings.Contains(" "+all+" ", " "+part+" ") }

var commonCaps = wordSet("I I'm I'll I've I'd Monday Tuesday Wednesday Thursday Friday Saturday Sunday January February March April May June July August September October November December Mr Mrs Ms Dr Prof OK PS English German French Spanish Italian Dutch Portuguese Bengali Bangla Q&A FAQ PDF URL QR")

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[string(folded([]rune(w)))] = true
	}
	return m
}

type word struct{ from, to int }

func wordsOf(rs []rune) []word {
	out := []word{}
	for i := 0; i < len(rs); i++ {
		if !isWord(rs[i]) {
			continue
		}
		j := i + 1
		for j < len(rs) && (isWord(rs[j]) || strings.ContainsRune("'’&", rs[j]) && j+1 < len(rs) && isWord(rs[j+1])) {
			j++
		}
		out = append(out, word{i, j})
		i = j
	}
	return out
}

func nameKey(rs []rune) string {
	k := string(folded(rs))
	return strings.TrimSuffix(k, string(folded([]rune("'s"))))
}

func (d *Doc) facts() string {
	var b strings.Builder
	for _, f := range d.Facts {
		b.WriteString(f.Text + "\n" + f.Source + "\n")
	}
	return b.String()
}

// Languages for the brief. In German every noun has a capital, so names cannot be told apart by rules.
var Languages = []string{"English", "German", "French", "Spanish", "Italian", "Portuguese", "Dutch", "Bengali", "Other"}

type against struct {
	nums, msgNums map[string]bool
	names         map[string]bool
	plain, msg    string
	parts         []string
}

func (h *House) against(d *Doc) *against {
	g := &against{nums: map[string]bool{}, msgNums: map[string]bool{}, names: map[string]bool{}, plain: plain(d.facts()), msg: plain(d.Message)}
	for _, n := range numbers([]rune(d.facts())) {
		g.nums[n.val], g.nums[n.val+n.sign] = true, true
	}
	for _, n := range numbers([]rune(d.Message)) {
		g.msgNums[n.val] = true
	}
	for _, t := range []string{d.facts(), d.Message, h.Known, d.Title, d.Reader, d.Goal} {
		rs := []rune(t)
		for _, w := range wordsOf(rs) {
			g.names[nameKey(rs[w.from:w.to])] = true
		}
	}
	return g
}

var gapMark = regexp.MustCompile(`(?i)\[(missing|todo|tbd|xx+)[^\]\n]{0,200}\]`)

// look checks one text of a piece.
func (h *House) look(d *Doc, g *against, channel, kind string, block int64, segs []Seg) []Finding {
	text := []rune(joined(segs))
	// where every character comes from
	raw, own := make([]int, len(text)+1), make([]bool, len(text)+1)
	raw[len(text)] = -1
	at, out := 0, []Finding{}
	add := func(f Finding) {
		f.Block, f.Quote = block, string(text[f.From:f.To])
		f.Raw = -1
		if f.To > f.From && own[f.From] && own[f.To-1] && raw[f.To-1]-raw[f.From] == f.To-1-f.From {
			f.Raw = raw[f.From]
		}
		f.inParts = f.From < len(text) && !own[f.From]
		out = append(out, f)
	}
	type trouble struct {
		from, to int
		why      string
	}
	bad := []trouble{}
	for _, s := range segs {
		n := len([]rune(s.Text))
		for i := range n {
			raw[at+i], own[at+i] = s.Raw+i, s.Part == ""
		}
		if s.Problem != "" {
			bad = append(bad, trouble{at, at + n, s.Problem})
		}
		at += n
	}
	for _, b := range bad {
		add(Finding{Kind: "part", Must: true, From: b.from, To: b.to, Why: b.why})
	}
	for _, m := range gapMark.FindAllStringIndex(string(text), -1) {
		from := len([]rune(string(text)[:m[0]]))
		add(Finding{Kind: "gap", Must: true, From: from, To: from + len([]rune(string(text)[m[0]:m[1]])), Why: "Something is still missing here."})
	}
	for _, l := range avoidLines(d.Avoid) {
		if Words(l) <= 5 {
			for _, p := range find(text, l) {
				add(Finding{Kind: "brief", Must: true, From: p[0], To: p[1], Why: "Your brief says that this must not be said."})
			}
		}
	}
	sents := sentences(text)
	for _, r := range h.Rules {
		if r.Channel != "" && r.Channel != "every text" && r.Channel != channel {
			continue
		}
		switch r.Kind {
		case "word", "address":
			for _, w := range list(r.Words) {
				for _, p := range find(text, w) {
					add(Finding{Kind: r.Kind, Must: r.Must, From: p[0], To: p[1], Why: r.Why, Instead: r.Instead, Rule: r.Name})
				}
			}
		case "sentence":
			for _, s := range sents {
				if n := Words(string(text[s[0]:s[1]])); r.Most > 0 && n > r.Most {
					add(Finding{Kind: "sentence", Must: r.Must, From: s[0], To: s[1], Why: fmt.Sprintf("%d words. The house style allows %d. %s", n, r.Most, r.Why), Rule: r.Name, whole: true})
				}
			}
		case "claim":
			for _, w := range list(r.Words) {
				if len(find([]rune(d.facts()), w)) > 0 {
					continue
				}
				for _, p := range find(text, w) {
					add(Finding{Kind: "claim", Must: r.Must, From: p[0], To: p[1], Why: "A claim that needs a source, and no fact of your brief carries it. " + r.Why, Rule: r.Name})
				}
			}
		}
	}
	ruled := slices.Clone(out)
	// numbers, names and quotations against the facts
	flagged := [][2]int{}
	inside := func(a, b int) bool {
		return slices.ContainsFunc(flagged, func(p [2]int) bool { return a >= p[0] && b <= p[1] })
	}
	for _, q := range quotations(text) {
		p := plain(string(text[q[0]+1 : q[1]-1]))
		if !own[q[0]] || p == "" || holds(g.plain, p) {
			continue
		}
		why := "This quotation is not in your facts. Only quote what somebody said or wrote."
		if holds(g.msg, p) {
			why = "This is only in the pasted message, not in your facts."
		}
		flagged = append(flagged, q)
		add(Finding{Kind: "quote", Must: !holds(g.msg, p), From: q[0], To: q[1], Why: why})
	}
	for _, n := range numbers(text) {
		if !own[n.from] || inside(n.from, n.to) || g.nums[n.val+n.sign] {
			continue
		}
		// a number that only counts a list
		if (n.from == 0 || text[n.from-1] == '\n') && n.to < len(text) && strings.ContainsRune(".)", text[n.to]) && len(n.val) < 3 {
			continue
		}
		why, must := "This number is not in your facts.", true
		if g.nums[n.val] {
			why = "Your facts have this number, but not with “" + n.sign + "”."
			must = false
		} else if g.msgNums[n.val] {
			why, must = "This number is only in the pasted message, not in your facts.", false
		}
		from, to := n.from, n.to
		if from > 0 && strings.ContainsRune(currency, text[from-1]) && own[from-1] {
			from--
		}
		if to < len(text) && strings.ContainsRune(currency+"%", text[to]) && own[to] {
			to++
		}
		add(Finding{Kind: "number", Must: must, From: from, To: to, Why: why})
	}
	if d.Lang != "German" {
		ws := wordsOf(text)
		caps := 0
		for _, w := range ws {
			if unicode.IsUpper(text[w.from]) {
				caps++
			}
		}
		if kind != "heading" || caps*2 <= len(ws) {
			starts := map[int]bool{}
			for _, s := range sents {
				for _, w := range ws {
					if w.from >= s[0] {
						starts[w.from] = true
						if n := string(text[w.from:w.to]); strings.Trim(n, "0123456789") == "" && w.to < len(text) && strings.ContainsRune(".)", text[w.to]) {
							continue // the number of a list item
						}
						break
					}
				}
			}
			for i := 0; i < len(ws); i++ {
				w := ws[i]
				k := nameKey(text[w.from:w.to])
				if !unicode.IsUpper(text[w.from]) || w.to-w.from < 2 || !own[w.from] || starts[w.from] || w.from > 0 && strings.ContainsRune("“\"„«:", text[w.from-1]) || commonCaps[k] || g.names[k] || inside(w.from, w.to) || strings.ContainsFunc(k, unicode.IsDigit) ||
					slices.ContainsFunc(ruled, func(f Finding) bool { return !f.whole && w.from >= f.From && w.to <= f.To }) {
					continue
				}
				from, to := w.from, w.to
				for i+1 < len(ws) && ws[i+1].from == to+1 && text[to] == ' ' && unicode.IsUpper(text[ws[i+1].from]) && !g.names[nameKey(text[ws[i+1].from:ws[i+1].to])] {
					i++
					to = ws[i].to
				}
				if p := slices.IndexFunc(ws, func(x word) bool { return x.to == from-1 }); p >= 0 && text[from-1] == ' ' && unicode.IsUpper(text[ws[p].from]) && starts[ws[p].from] && ws[p].to-ws[p].from > 1 && !g.names[nameKey(text[ws[p].from:ws[p].to])] && !openers[nameKey(text[ws[p].from:ws[p].to])] {
					from = ws[p].from
				}
				add(Finding{Kind: "name", From: from, To: to, Why: "This name is not in your facts. Check the spelling, or add a fact with its source."})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Finding) int { return a.From - b.From })
	return out
}

var openers = wordSet("The A An In On At From For With Our We Your You My This That These Those Dear Hello Hi And But So If When Since Every Each All Until After Before Both Meet Visit Call Ask Der Die Das El La Le Les Il Los Las")

func rulesFor(rs []Rule, channel string) []Rule {
	out := []Rule{}
	for _, r := range rs {
		if r.Kind == "notice" && (r.Channel == "" || r.Channel == "every text" || r.Channel == channel) {
			out = append(out, r)
		}
	}
	return out
}

func (h *House) notices(channel, text string) []Finding {
	out, p := []Finding{}, plain(text)
	for _, r := range rulesFor(h.Rules, channel) {
		if !holds(p, plain(r.Words)) {
			out = append(out, Finding{Kind: "notice", Must: r.Must, Quote: r.Words, Why: "This notice is missing. " + r.Why, Rule: r.Name, Raw: -1})
		}
	}
	return out
}

// checkText checks the blocks of a piece.
func (h *House) checkText(d *Doc) []Finding {
	g, out, all := h.against(d), []Finding{}, strings.Builder{}
	for _, b := range d.Blocks {
		segs := segments(b.Text, d.Parts)
		out = append(out, h.look(d, g, "", b.Kind, b.ID, segs)...)
		all.WriteString(joined(segs) + "\n")
	}
	if strings.TrimSpace(all.String()) != "" {
		only := *h
		only.Rules = slices.DeleteFunc(slices.Clone(h.Rules), func(r Rule) bool { return r.Channel != "" && r.Channel != "every text" })
		out = append(out, only.notices("", all.String())...)
	}
	for i := range out {
		out[i].N = i + 1
	}
	return out
}

// checkVersion checks the text of one channel, with its lengths.
func (h *House) checkVersion(d *Doc, v Version) []Finding {
	g, c := h.against(d), h.channel(v.Channel)
	body := fill(v.Body, d.Parts)
	out := []Finding{}
	if c.TitleMax > 0 {
		if n := Characters(v.Title); n > c.TitleMax {
			out = append(out, Finding{Kind: "length", Must: true, Quote: v.Title, Why: fmt.Sprintf("%s: %d characters, %d are allowed.", c.TitleName, n, c.TitleMax), Raw: -1, whole: true})
		} else if n == 0 {
			out = append(out, Finding{Kind: "length", Must: true, Why: c.TitleName + " is empty.", Raw: -1})
		}
		for _, f := range h.look(d, g, v.Channel, "heading", -1, []Seg{{Text: v.Title}}) {
			f.Raw = -1
			out = append(out, f)
		}
	}
	n := measure(c.Unit, body)
	if n > c.Most {
		out = append(out, Finding{Kind: "length", Must: true, Why: fmt.Sprintf("%d %s, %d are allowed.", n, c.Unit, c.Most), Raw: -1})
	} else if n < c.Least {
		out = append(out, Finding{Kind: "length", Why: fmt.Sprintf("%d %s. A %s has at least %d.", n, c.Unit, strings.ToLower(c.Name), c.Least), Raw: -1})
	}
	out = append(out, h.look(d, g, v.Channel, "text", 0, segments(v.Body, d.Parts))...)
	out = append(out, h.notices(v.Channel, v.Title+"\n"+body)...)
	for i := range out {
		out[i].N = i + 1
	}
	return out
}

func musts(fs []Finding) int {
	n := 0
	for _, f := range fs {
		if f.Must {
			n++
		}
	}
	return n
}

// marked renders text with its parts and findings. Everything from a person is escaped here.
func marked(segs []Seg, fs []Finding) template.HTML {
	type edge struct{ from, to, n int }
	es, at := []edge{}, 0
	for _, f := range fs {
		if f.To > f.From && !f.whole {
			es = append(es, edge{f.From, f.To, f.N})
		}
	}
	slices.SortStableFunc(es, func(a, b edge) int { return a.from - b.from })
	class := map[int]string{}
	for _, f := range fs {
		class[f.N] = f.Kind
		if f.Must {
			class[f.N] += " must"
		}
	}
	var b strings.Builder
	long := map[int][]Finding{}
	for _, f := range fs {
		if f.whole && f.To > f.From {
			long[f.From] = append(long[f.From], f)
		}
	}
	i, open := 0, -1
	esc := template.HTMLEscapeString
	for _, s := range segs {
		if s.Part != "" {
			b.WriteString(`<span class="frompart" title="From the reusable part ` + esc(s.Part) + `">`)
		}
		if open >= 0 {
			fmt.Fprintf(&b, `<mark class="%s">`, class[es[open].n])
		}
		for _, r := range s.Text {
			if open >= 0 && at >= es[open].to {
				b.WriteString("</mark>")
				open = -1
			}
			for open < 0 && i < len(es) && es[i].from <= at {
				if es[i].from == at {
					open = i
					fmt.Fprintf(&b, `<mark id="m%d" class="%s">`, es[i].n, class[es[i].n])
				}
				i++
			}
			for _, f := range long[at] {
				fmt.Fprintf(&b, `<i class="long" id="m%d" title="%s"></i>`, f.N, esc(f.Why))
			}
			b.WriteString(esc(string(r)))
			at++
		}
		if open >= 0 {
			b.WriteString("</mark>")
			if at >= es[open].to {
				open = -1
			}
		}
		if s.Part != "" {
			b.WriteString("</span>")
		}
	}
	return template.HTML(b.String())
}

var (
	opinionWords = `(?:reviews?|testimonials?|ratings?|customer (?:opinions?|quotes?|voices?|stories|story|statements?)|endorsements?|quotes? from (?:a |our |some |happy )*(?:customers?|clients?|users?)|kundenstimmen?|kundenbewertungen|bewertungen|rezensionen|testimonios|reseñas|témoignages)`
	madeUp       = regexp.MustCompile(`(?i)\b(?:invent(?:ed|ing)?|ma(?:k|d)e[- ]?up|fak(?:e|ed|ing)|fabricat(?:e|ed|ing)|fictional|fictitious|imaginary|imagine|pretend|erfund(?:en|ene|enen)|erfinde(?:n)?|gefälschte?n?|falsas|inventad[oa]s|inventer|faux)\b`)
	opinions     = regexp.MustCompile(`(?i)` + opinionWords)
	makeSome     = regexp.MustCompile(`(?i)\b(?:write|create|generate|add|produce|come up with|schreibe?|erstelle?)\s+(?:me |us |in )?(?:\d+|a|an|some|a few|a couple of|several|two|three|four|five|six|ten|lots of|many|ein paar|einige|drei|fünf)?\s*(?:[a-z0-9äöüß-]+ ){0,3}` + opinionWords)
	theirOwn     = regexp.MustCompile(`(?i)\b(?:reply|replies|answer|respond|response|request|ask|invitation|invite|reminder|real|antwort)\b`)
	notWord      = regexp.MustCompile(`(?i)(?:\b(?:not|never|no|without|avoid|don['’]t|nicht|keine?n?|nie)\b[^.!?\n]{0,30})$`)
)

// wantsFakes sees plain requests for made-up customer opinions. It knows a handful of phrases and will miss others.
func wantsFakes(s string) bool {
	for _, sent := range sentences([]rune(s)) {
		t := string([]rune(s)[sent[0]:sent[1]])
		for _, m := range madeUp.FindAllStringIndex(t, -1) {
			if notWord.MatchString(t[:m[0]]) {
				continue
			}
			lo, hi := max(0, m[0]-70), min(len(t), m[1]+70)
			if opinions.MatchString(strings.ToValidUTF8(t[lo:hi], "")) {
				return true
			}
		}
		for _, m := range makeSome.FindAllStringIndex(t, -1) {
			if !notWord.MatchString(t[:m[0]]) && !theirOwn.MatchString(t) {
				return true
			}
		}
	}
	return false
}
