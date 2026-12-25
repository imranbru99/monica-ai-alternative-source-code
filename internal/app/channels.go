package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// Channel is one form a piece can take, with its own lengths.
type Channel struct {
	Key, Name, TitleName, Unit, Help string
	TitleMax, Least, Most            int
}

// Channels in the order of the page. A workspace can change the lengths.
var Channels = []Channel{
	{Key: "email", Name: "Email", TitleName: "Subject", TitleMax: 60, Most: 200, Unit: "words", Help: "Greeting, text and one request. Headings are left out."},
	{Key: "blog", Name: "Blog post", TitleName: "Headline", TitleMax: 70, Least: 120, Most: 900, Unit: "words", Help: "The whole piece with its headings."},
	{Key: "short", Name: "Short post", Most: 280, Unit: "characters", Help: "Whole sentences until the space is used up, and the request. Networks count in their own ways, so look there once more."},
	{Key: "product", Name: "Product text", TitleName: "Product name", TitleMax: 60, Most: 90, Unit: "words", Help: "The first paragraphs and lists."},
	{Key: "press", Name: "Press note", TitleName: "Headline", TitleMax: 90, Least: 60, Most: 400, Unit: "words", Help: "Headline, text and quotations, then the reusable part “About us” if you have one."},
	{Key: "reply", Name: "Reply", TitleName: "Subject", TitleMax: 78, Most: 150, Unit: "words", Help: "An answer to the message pasted into the brief."},
}

func channel(key string) (Channel, bool) {
	for _, c := range Channels {
		if c.Key == key {
			return c, true
		}
	}
	return Channel{}, false
}

func (h *House) channel(key string) Channel {
	if c, ok := h.Sizes[key]; ok {
		return c
	}
	c, _ := channel(key)
	return c
}

// Kinds of blocks.
var Kinds = []string{"text", "heading", "list", "quote", "ask"}

func items(s string) []string {
	out := []string{}
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		for _, p := range []string{"- ", "* ", "• "} {
			l = strings.TrimPrefix(l, p)
		}
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// bodyOf writes blocks as the plain body of a version: "## " for headings, "- " for lists, "> " for quotations.
func bodyOf(bs []Block) string {
	out := []string{}
	for _, b := range bs {
		t := strings.TrimSpace(b.Text)
		if t == "" {
			continue
		}
		switch b.Kind {
		case "heading":
			t = "## " + oneLine(t)
		case "list":
			t = "- " + strings.Join(items(t), "\n- ")
		case "quote":
			t = "> " + strings.ReplaceAll(t, "\n", "\n> ")
		}
		out = append(out, t)
	}
	return strings.Join(out, "\n\n")
}

// blocksOf reads such a body back.
func blocksOf(body string) []Block {
	out := []Block{}
	for _, l := range strings.Split(body, "\n") {
		l = strings.TrimRight(l, " \t")
		kind, text := "text", l
		switch {
		case strings.TrimSpace(l) == "":
			out = append(out, Block{})
			continue
		case strings.HasPrefix(l, "## "):
			kind, text = "heading", l[3:]
		case strings.HasPrefix(l, "- "):
			kind, text = "list", l[2:]
		case strings.HasPrefix(l, "> "):
			kind, text = "quote", l[2:]
		}
		if n := len(out); n > 0 && out[n-1].Kind == kind && kind != "heading" {
			out[n-1].Text += "\n" + text
			continue
		}
		out = append(out, Block{Kind: kind, Text: text})
	}
	kept := out[:0]
	for _, b := range out {
		if b.Kind != "" {
			kept = append(kept, b)
		}
	}
	return kept
}

// basis identifies the text a version was made from.
func basis(d *Doc) string {
	h := sha256.New()
	fmt.Fprintf(h, "%q", d.Title)
	for _, b := range d.Blocks {
		fmt.Fprintf(h, "%q%q", b.Kind, fill(b.Text, d.Parts))
	}
	return hex.EncodeToString(h.Sum(nil))[:20]
}

// shape makes a version by rules: it only picks whole sentences of the piece and never writes new ones.
// The second result lists what did not fit.
func (h *House) shape(d *Doc, key string) (Version, []string) {
	c, v := h.channel(key), Version{Channel: key, Origin: "rules", Basis: basis(d)}
	if c.TitleMax > 0 {
		v.Title = d.Title
		if key == "reply" {
			v.Title = "Re: " + d.Title
		}
	}
	use := map[string]string{"email": "text list quote", "blog": "heading text list quote ask", "short": "text", "product": "text list", "press": "text list quote", "reply": "text list"}[key]
	var pick, ask []Block
	for _, b := range d.Blocks {
		if strings.TrimSpace(b.Text) == "" {
			continue
		}
		if b.Kind == "ask" && key != "blog" && key != "product" && key != "press" {
			ask = append(ask, b)
		} else if strings.Contains(use, b.Kind) {
			pick = append(pick, b)
		}
	}
	has := func(name string) bool { return strings.TrimSpace(d.Parts[partKey(name)]) != "" }
	front, back := []Block{}, ask
	if key == "email" || key == "reply" {
		front = append(front, Block{Kind: "text", Text: "Hello,"})
		if has("Email closing") {
			back = append(back, Block{Kind: "text", Text: "[[Email closing]]"})
		}
	}
	if key == "press" && has("About us") {
		back = append(back, Block{Kind: "text", Text: "[[About us]]"})
	}
	for _, r := range rulesFor(h.Rules, key) {
		if !holds(plain(fill(bodyOf(append(append([]Block{}, pick...), back...)), d.Parts)), plain(r.Words)) {
			back = append(back, Block{Kind: "text", Text: r.Words})
		}
	}
	whole := func(mid []Block) string {
		return bodyOf(append(append(append([]Block{}, front...), mid...), back...))
	}
	fits := func(mid []Block) bool { return measure(c.Unit, fill(whole(mid), d.Parts)) <= c.Most }
	mid, left, full := []Block{}, []string{}, false
	for _, b := range pick {
		if !full && fits(append(append([]Block{}, mid...), b)) {
			mid = append(mid, b)
			continue
		}
		units := items(b.Text)
		if b.Kind != "list" && b.Kind != "heading" {
			units = units[:0]
			rs := []rune(b.Text)
			for _, s := range sentences(rs) {
				units = append(units, string(rs[s[0]:s[1]]))
			}
		}
		part := Block{Kind: b.Kind}
		for _, u := range units {
			next := u
			if part.Text != "" {
				next = part.Text + map[bool]string{true: "\n", false: " "}[b.Kind == "list"] + u
			}
			if !full && fits(append(append([]Block{}, mid...), Block{Kind: b.Kind, Text: next})) {
				part.Text = next
			} else {
				full = true
				left = append(left, fill(u, d.Parts))
			}
		}
		if part.Text != "" {
			mid = append(mid, part)
		}
	}
	for len(mid) > 0 && mid[len(mid)-1].Kind == "heading" { // a heading with nothing under it
		mid = mid[:len(mid)-1]
	}
	v.Body = whole(mid)
	return v, left
}
