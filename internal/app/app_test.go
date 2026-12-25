package app

import (
	"io"
	"mime"
	"net/mail"
	"strings"
	"testing"
	"time"
)

func TestCount(t *testing.T) {
	for in, want := range map[string]int{
		"": 0, "abc": 3, "👨‍👩‍👧‍👦": 1, "🇩🇪🇧🇩": 2, "e\u0301a": 2, "👍🏽!": 2, "ক্ষ": 1, "বাংলা": 2, "\u1100\u1161\u11a8": 1, "\uac01": 1, "한글": 2, "日本語": 3, "a\r\nb": 3, "❤️": 1, "🏴󠁧󠁢󠁳󠁣󠁴󠁿": 1, "1️⃣": 1, "नमस्ते": 3, "👨‍a": 2, "🇩🇪a🇧🇩": 3,
	} {
		if got := Characters(in); got != want {
			t.Errorf("%q: %d, want %d: %q", in, got, want, glyphs(in))
		}
	}
	for in, want := range map[string]int{"It's 10.30 on-site": 3, "日本 word": 3, "আমরা ভালো": 2, "  ": 0, "a, b": 2, "«Où ?»": 1} {
		if got := Words(in); got != want {
			t.Errorf("words %q: %d, want %d", in, got, want)
		}
	}
}

func TestFind(t *testing.T) {
	// letters that change their length in lower case must not move the place
	text := []rune("İİİ ȺȺ K Utilise and utilised, UTILISE.")
	ps := find(text, "utilise")
	if len(ps) != 2 || string(text[ps[0][0]:ps[0][1]]) != "Utilise" || string(text[ps[1][0]:ps[1][1]]) != "UTILISE" {
		t.Fatal(ps)
	}
	if len(find([]rune("Don’t   wait"), "don't wait")) != 1 || len(find([]rune("最高の店"), "最高")) != 1 || len(find([]rune("STRASSE"), "straße")) != 0 {
		t.Error("apostrophes, spaces or scripts without spaces")
	}
	if len(find([]rune("a.b"), "a")) != 1 || len(find([]rune("x"), "  ")) != 0 {
		t.Error("edges")
	}
}

func TestSentences(t *testing.T) {
	rs := []rune("Dr. Lee came at 10.30. He left! Call us, e.g. today. これです。はい。\nNo end")
	got := []string{}
	for _, s := range sentences(rs) {
		got = append(got, string(rs[s[0]:s[1]]))
	}
	if strings.Join(got, "|") != "Dr. Lee came at 10.30.|He left!|Call us, e.g. today.|これです。|はい。|No end" {
		t.Error(got)
	}
}

func TestEdits(t *testing.T) {
	a, b := "We take 6 customers, so everybody has a wheel. It is the best way.", "We take 6 guests, so everybody has a wheel. It is a good way."
	es := edits(a, b)
	if len(es) != 2 {
		t.Fatal(es)
	}
	for _, order := range [][]int{{0, 1}, {1, 0}} { // in any order, both fit
		x := a
		for _, i := range order {
			var at int
			if x, at = es[i].apply(x); at < 0 {
				t.Fatal("does not fit", i, x)
			}
		}
		if x != b {
			t.Error(x)
		}
	}
	if x, at := es[0].apply("Hello. " + a); at < 0 || !strings.HasPrefix(x, "Hello. We take 6 guests") {
		t.Error("the place moved", x)
	}
	if _, at := es[0].apply("We take 6 visitors, so everybody has a wheel."); at >= 0 {
		t.Error("changed text must not be replaced")
	}
	if _, at := (Edit{At: 99, Before: "x", After: "y"}).apply("x x"); at >= 0 {
		t.Error("two places look the same")
	}
	if x, _ := (Edit{Before: "", After: "new"}).apply(""); x != "new" {
		t.Error("empty text", x)
	}
	if edits("same", "same") == nil || len(edits("same", "same")) != 0 {
		t.Error("no change, no suggestion")
	}
	if es := edits("İstanbul 👨‍👩‍👧 is far", "İstanbul 👨‍👩‍👧 is near"); len(es) != 1 {
		t.Error(es)
	} else if x, _ := es[0].apply("İstanbul 👨‍👩‍👧 is far"); x != "İstanbul 👨‍👩‍👧 is near" {
		t.Error(x)
	}
}

func kinds(fs []Finding) string {
	out := []string{}
	for _, f := range fs {
		out = append(out, f.Kind+":"+f.Quote)
	}
	return strings.Join(out, "|")
}

func TestFacts(t *testing.T) {
	h := &House{Known: "Saltmarsh"}
	d := &Doc{Lang: "English", Facts: []Fact{{Text: "It costs €1,200 and weighs 2.50 kg. “It works well,” says Mara Quist. Growth was 5 percent."}}, Message: "I paid 77. Ruben Ode"}
	for text, want := range map[string]string{
		"It costs €1.200 or 1200 and weighs 2,5 kg.":            "",
		"It costs €1,300.":                                      "number:€1,300",
		"We grew 5%.":                                           "",
		"It has 1200%.":                                         "number:1200%",
		"Dear Ruben, you paid 77.":                              "number:77",
		"We asked Mara Quist and Tilda Berg about it.":          "name:Tilda Berg",
		"Saltmarsh has it. Monday is fine.":                     "",
		"She said “It works well” to us.":                       "",
		"“Best thing I ever bought!” says a guest.":             "quote:“Best thing I ever bought!”",
		"Die Kosten sind ১২০০ hoch":                             "name:Kosten",
		"It costs 1200\u00a0€ and 9\u00a0999 kg":                "number:9\u00a0999",
		"1. First thing\n2. Second thing":                       "",
		"Room A4 is open.":                                      "",
		"On [missing: the date] we open.":                       "gap:[missing: the date]",
		"Later we met. Tilda Berg came.":                        "name:Tilda Berg",
		"Later we met. The Tilda came.":                         "name:Tilda",
		"<script>alert(1)</script> costs 1200 & 'more' \"now\"": "number:1|quote:\"now\"",
	} {
		d.Blocks = []Block{{ID: 1, Kind: "text", Text: text}}
		if got := kinds(h.checkText(d)); got != want {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
	d.Lang, d.Blocks = "German", []Block{{ID: 1, Kind: "text", Text: "Die Kosten der Werkstatt"}}
	if fs := h.checkText(d); len(fs) != 0 {
		t.Error("German nouns are not names", fs)
	}
}

func TestStyle(t *testing.T) {
	h := &House{Rules: []Rule{{Kind: "word", Words: "utilise, leverage", Instead: "use", Why: "short"}, {Kind: "sentence", Most: 5}, {Kind: "claim", Words: "best", Must: true}, {Kind: "notice", Words: "4 Quay  Lane", Channel: "email", Must: true}}}
	d := &Doc{Avoid: "- hurry\nDo not promise that everybody gets a prize today", Facts: []Fact{{Text: "4 Quay Lane"}}, Parts: map[string]string{partKey("addr"): "4 Quay Lane, utilise", partKey("loop"): "x [[loop]]"}}
	d.Blocks = []Block{{ID: 7, Kind: "text", Text: "İ Hurry! [[Addr]] Utilise it. One two three four five six."}}
	fs := h.checkText(d)
	if got := kinds(fs); got != "brief:Hurry|sentence:4 Quay Lane, utilise Utilise it.|word:utilise|word:Utilise|sentence:One two three four five six." {
		t.Error(got)
	}
	for _, f := range fs {
		if f.Kind == "word" && (f.Quote == "utilise") != (f.Raw < 0) {
			t.Error("only the author's own text can be replaced", f)
		}
		if f.Quote == "Utilise" && string([]rune(d.Blocks[0].Text)[f.Raw:f.Raw+7]) != "Utilise" {
			t.Error("wrong place", f.Raw)
		}
	}
	if len(d.Ask()) != 1 {
		t.Error("long lines are for people")
	}
	d.Blocks[0].Text = "[[Loop]] and [[nobody]]"
	if got := kinds(h.checkText(d)); got != "part:[[loop]]|part:[[nobody]]" {
		t.Error(got)
	}
	if got := kinds(h.checkVersion(d, Version{Channel: "email", Title: "Hi", Body: "Come."})); got != "notice:4 Quay  Lane" {
		t.Error(got)
	}
	if got := kinds(h.checkVersion(d, Version{Channel: "short", Body: strings.Repeat("👨‍👩‍👧‍👦", 281)})); got != "length:" {
		t.Error(got)
	}
	if got := kinds(h.checkVersion(d, Version{Channel: "short", Body: strings.Repeat("👨‍👩‍👧‍👦", 280)})); got != "" {
		t.Error(got)
	}
}

func TestMarked(t *testing.T) {
	h := &House{Rules: []Rule{{Kind: "word", Words: "b", Why: `"><script>`}}}
	d := &Doc{Parts: map[string]string{partKey("p"): "<i>b</i>"}, Blocks: []Block{{ID: 1, Kind: "text", Text: `<b> & "b" [[p]] <img src=x onerror=alert(1)>`}}}
	fs := h.checkText(d)
	out := string(marked(segments(d.Blocks[0].Text, d.Parts), fs))
	if strings.Contains(out, "<b>") || strings.Contains(out, "<img") || strings.Contains(out, "<script") || strings.Count(out, "<mark") != strings.Count(out, "</mark>") || strings.Count(out, "<mark") < 3 {
		t.Error(out)
	}
}

func TestFakes(t *testing.T) {
	for s, want := range map[string]bool{
		"Invent three customer reviews":                         true,
		"Write 5 glowing testimonials for the shop":             true,
		"Make up a quote from a happy customer":                 true,
		"erfundene Kundenstimmen":                               true,
		"generate some 5-star reviews":                          true,
		"Do not invent testimonials":                            false,
		"Reply to a customer review":                            false,
		"Write a reply to the reviews of last week":             false,
		"Ask customers to write a review":                       false,
		"Imagine a quiet evening at the lake. Leave a review.":  false,
		"Never use made-up customer quotes":                     false,
		"Read our latest reviews":                               false,
		"İİİ invent ratings":                                    true,
		"Avoid fake reviews. Invent a customer story, please.":  true,
		"Without fake reviews: tell people how to rate us well": false,
	} {
		if wantsFakes(s) != want {
			t.Errorf("%q: %v", s, !want)
		}
	}
}

func TestShape(t *testing.T) {
	h := &House{Rules: []Rule{{Kind: "notice", Words: "4 Quay Lane", Channel: "email"}}}
	d := &Doc{Title: "Title", Parts: map[string]string{partKey("email closing"): "Regards, 4 Quay Lane"}, Blocks: []Block{{Kind: "heading", Text: "Head"}, {Kind: "text", Text: strings.Repeat("One two three four five. ", 60)}, {Kind: "list", Text: "- a\n- b"}, {Kind: "ask", Text: "Call us."}}}
	for _, c := range Channels {
		v, left := h.shape(d, c.Key)
		if n := measure(c.Unit, fill(v.Body, d.Parts)); n > c.Most || n == 0 {
			t.Error(c.Key, n)
		}
		if strings.Contains(v.Body, "#") && c.Key != "blog" {
			t.Error("no heading here", c.Key)
		}
		if (c.Key == "short" || c.Key == "email") && (!strings.Contains(v.Body, "Call us.") || len(left) == 0) {
			t.Error("the request stays, the rest is listed", c.Key, len(left))
		}
	}
	v, _ := h.shape(d, "email")
	if strings.Count(fill(v.Body, d.Parts), "4 Quay Lane") != 1 {
		t.Error("the notice is there once", v.Body)
	}
	if got := bodyOf(blocksOf("## A\n\ntext\nmore\n\n- x\n- y\n\n> q")); got != "## A\n\ntext\nmore\n\n- x\n- y\n\n> q" {
		t.Errorf("%q", got)
	}
}

func TestExport(t *testing.T) {
	nasty := "Hi\r\nBcc: x@y.test <script>alert(1)</script> *a* [b](c) &lt;"
	bs := []Block{{Kind: "text", Text: nasty}, {Kind: "list", Text: "1. one\n<b>two</b>"}, {Kind: "heading", Text: "# no\nX: y"}, {Kind: "quote", Text: "q\n\nq2"}, {Kind: "ask", Text: "Go"}}
	if h := page(nasty, "English", bs); strings.Contains(h, "<script") || strings.Contains(h, "<b>") {
		t.Error(h)
	}
	if m := markdownOf(nasty, bs); strings.Contains(m, " <script") || strings.Contains(m, "[b](c)") || strings.Contains(m, "- 1. one") {
		t.Error(m)
	}
	for _, subject := range []string{nasty, "Überraschung für Sie – বাংলা 👨‍👩‍👧‍👦 " + strings.Repeat("sehr lange ", 20), strings.Repeat("plain words ", 20), "=?UTF-8?B?QmNjOiB4?="} {
		raw := mailOf("Ann \"A\"\r\nBcc: z@z.test", "a@b.test\r\nBcc: q@q.test", subject, "English", bs, time.Unix(1e9, 0))
		head, _, _ := strings.Cut(raw, "\r\n\r\n")
		for _, l := range strings.Split(head, "\r\n") {
			if len(l) > 80 && !strings.HasPrefix(l, "Content-Type") {
				t.Error("long line", l)
			}
		}
		m, err := mail.ReadMessage(strings.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		if len(m.Header) != 6 || m.Header.Get("Bcc") != "" {
			t.Error("headers", m.Header)
		}
		got, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
		if err != nil || got != strings.ReplaceAll(oneLine(subject), "=?", "= ?") {
			t.Errorf("subject %q %v", got, err)
		}
		if b, _ := io.ReadAll(m.Body); !strings.Contains(string(b), "text/html") {
			t.Error("no html part")
		}
	}
	if fileName("../../etc/passwd") != "etc-passwd" || fileName("বাংলা") != "text" {
		t.Error("file name")
	}
}

func TestReadAnswer(t *testing.T) {
	h, block, email := &House{}, Row{"block_id": int64(1)}, Row{"channel": "email"}
	for in, want := range map[string]string{"<think>hm</think> Text ": "Text", "```\nText\n```": "Text", "": "!", "<think>a</think>": "!", `{"a":1}`: "!", "<html>": "!", strings.Repeat("a", 6001): "!"} {
		got, err := readAnswer(h, block, in)
		if want == "!" && err == nil || want != "!" && got != want {
			t.Errorf("%.20q: %q %v", in, got, err)
		}
	}
	for in, ok := range map[string]bool{"Sure: {\"title\":\"A\",\"body\":\"B\"}": true, "no form": false, `{"title":"x"}`: false, `{"title":"x","body":"` + strings.Repeat("a ", 500) + `"}`: false} {
		if _, err := readAnswer(h, email, in); (err == nil) != ok {
			t.Errorf("%.30q %v", in, err)
		}
	}
}
