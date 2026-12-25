package app

import (
	"fmt"
	"html/template"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/monica-ai-alternative-source-code/internal/platform"
)

const noFakes = platform.UserError("Blotter does not make up customer opinions, reviews or testimonials. Quote what somebody really said and add it as a fact with its source, or ask your customers.")

const mostBlocks, mostText = 60, 20000

func day(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return "", platform.UserError("Enter a day as year-month-day.")
	}
	return s, nil
}

// brief reads and checks the fields of a brief.
func brief(get func(string) string) (Row, error) {
	out := Row{"title": oneLine(get("title")), "lang": get("lang")}
	if out.S("title") == "" {
		return nil, platform.UserError("Give the piece a title.")
	}
	if len([]rune(out.S("title"))) > 200 {
		return nil, platform.UserError("The title is longer than 200 characters.")
	}
	for _, k := range []string{"reader", "goal", "avoid", "message"} {
		v := tidy(get(k))
		if len([]rune(v)) > 8000 {
			return nil, platform.UserError("This field is longer than 8,000 characters.")
		}
		out[k] = v
	}
	for _, k := range []string{"title", "reader", "goal"} {
		if wantsFakes(out.S(k)) {
			return nil, noFakes
		}
	}
	if !slices.Contains(Languages, out.S("lang")) {
		out["lang"] = "English"
	}
	d, err := day(get("out_on"))
	out["out_on"] = d
	return out, err
}

func factOf(text, source string) (Row, error) {
	text, source = tidy(text), oneLine(source)
	switch {
	case text == "":
		return nil, platform.UserError("Write the fact first.")
	case len([]rune(text)) > 2000 || len([]rune(source)) > 400:
		return nil, platform.UserError("A fact has up to 2,000 characters and its source up to 400.")
	case wantsFakes(text) || wantsFakes(source):
		return nil, noFakes
	}
	return Row{"text": text, "source": source}, nil
}

// create starts a piece. facts are pairs of text and source.
func (s *service) create(ws, uid int64, b Row, blocks []Block, facts []Row, private bool) (int64, error) {
	if len(blocks) > mostBlocks || len(facts) > 100 {
		return 0, platform.UserError("A piece has up to 60 blocks and 100 facts.")
	}
	var id int64
	err := s.tx(func(db store) error {
		b["workspace_id"], b["user_id"], b["private"], b["created_at"], b["updated_at"] = ws, uid, private, platform.Now(), platform.Now()
		var err error
		if id, err = db.Insert("pieces", b); err != nil {
			return err
		}
		for i, x := range blocks {
			if _, err := db.Insert("blocks", Row{"piece_id": id, "pos": i + 1, "kind": x.Kind, "about": x.About, "text": x.Text, "by_person": x.Text != "", "user_id": uid, "updated_at": platform.Now()}); err != nil {
				return err
			}
		}
		for _, f := range facts {
			f["piece_id"] = id
			if _, err := db.Insert("facts", f); err != nil {
				return err
			}
		}
		p, err := piece(db, ws, uid, id)
		if err != nil {
			return err
		}
		if err := db.Run("INSERT INTO hands(piece_id,user_id) VALUES(?,?)", id, uid); err != nil {
			return err
		}
		_, err = record(db, p, uid, "Started", false, "")
		return err
	})
	return id, err
}

func (s *service) url(c *ctx, rest string) string {
	return "/app/pieces/" + strconv.FormatInt(c.ID("id"), 10) + rest
}

// view collects what every page of a piece needs.
func (s *service) view(c *ctx, tab string) (Row, Row, *Doc, *House, error) {
	db := s.a.DB
	p, err := piece(db, c.WSID(), c.UID(), c.ID("id"))
	if err != nil {
		return nil, nil, nil, nil, err
	}
	d, err := document(db, p)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	h, err := s.house(db, c.WSID())
	if err != nil {
		return nil, nil, nil, nil, err
	}
	o, _ := db.One("SELECT name FROM users WHERE id=?", p.I("user_id"))
	live, _ := db.One("SELECT id,n,created_at FROM history WHERE id=?", p.I("live_id"))
	return Row{"Title": p.S("title"), "P": p, "Doc": d, "Tab": tab, "Owner": o.S("name"), "Mine": p.I("user_id") == c.UID(), "Live": live,
		"Locked": p.S("status") == "approved", "Write": c.Can("editor") && p.S("status") != "approved", "Model": s.model(c.WSID()).Ready(),
		"OpenRemarks":     db.Int("SELECT COUNT(*) FROM remarks WHERE piece_id=? AND done=0", p.I("id")),
		"OpenSuggestions": db.Int("SELECT COUNT(*) FROM suggestions WHERE piece_id=? AND status='open'", p.I("id")),
	}, p, d, h, nil
}

// Shown is a block with everything around it on the page.
type Shown struct {
	Block
	N           int
	HTML        template.HTML
	Findings    []Finding
	Remarks     []Row
	Suggestions []Row
	By          string
	Words       int
	First, Last bool
}

func (s *service) suggestionsOf(d *Doc, id int64) (map[int64][]Row, error) {
	rs, err := s.a.DB.All("SELECT s.*,COALESCE(u.name,'Somebody') AS name FROM suggestions s LEFT JOIN users u ON u.id=s.user_id WHERE s.piece_id=? AND s.status='open' ORDER BY s.block_id,s.pos,s.id", id)
	out := map[int64][]Row{}
	for _, r := range rs {
		text, found := "", false
		for _, b := range d.Blocks {
			if b.ID == r.I("block_id") {
				text, found = b.Text, true
			}
		}
		r["Fits"] = found && editOf(r).place(text) >= 0
		// the words around it are cut in the middle: show whole words only
		pre, post := r.S("pre"), r.S("post")
		if _, rest, ok := strings.Cut(pre, " "); ok && int(r.I("pos")) > len([]rune(pre)) {
			pre = "… " + rest
		}
		if i := strings.LastIndex(post, " "); i > 0 && !strings.HasSuffix(text, post) {
			post = post[:i] + " …"
		}
		r["Before"], r["Behind"] = pre, post
		out[r.I("block_id")] = append(out[r.I("block_id")], r)
	}
	return out, err
}

func editOf(r Row) Edit {
	return Edit{At: int(r.I("pos")), Before: r.S("before"), After: r.S("after"), Pre: r.S("pre"), Post: r.S("post")}
}

func (s *service) pieceRoutes() {
	a, db := s.a, s.a.DB
	a.Member("GET /app/pieces", "viewer", func(c *ctx) error {
		where, args := "p.workspace_id=? AND (p.private=0 OR p.user_id=?)", []any{c.WSID(), c.UID()}
		st := c.F("state")
		if slices.Contains([]string{"draft", "review", "approved"}, st) {
			where, args = where+" AND p.status=?", append(args, st)
		}
		if q := c.F("q"); q != "" {
			q = "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(q) + "%"
			where, args = where+` AND (p.title LIKE ? ESCAPE '\' OR EXISTS(SELECT 1 FROM blocks b WHERE b.piece_id=p.id AND b.text LIKE ? ESCAPE '\'))`, append(args, q, q)
		}
		pg := max(1, Row{"n": c.F("page")}.I("n"))
		rs, err := db.All("SELECT p.*,COALESCE(u.name,'') AS owner,(SELECT COUNT(*) FROM blocks b WHERE b.piece_id=p.id) AS n,(SELECT COUNT(*) FROM blocks b WHERE b.piece_id=p.id AND b.text!='') AS full,(SELECT COUNT(*) FROM suggestions g WHERE g.piece_id=p.id AND g.status='open') AS waiting FROM pieces p LEFT JOIN users u ON u.id=p.user_id WHERE "+where+" ORDER BY p.updated_at DESC,p.id DESC LIMIT 31 OFFSET ?", append(args, (pg-1)*30)...)
		if err != nil {
			return err
		}
		for _, r := range rs {
			r["Out"] = niceDay(r.S("out_on"))
		}
		more := len(rs) > 30
		return c.Render("pieces", Row{"Title": "Pieces", "Rows": rs[:min(30, len(rs))], "State": st, "Q": c.F("q"), "More": more, "Next": pg + 1, "Prev": pg - 1, "Write": c.Can("editor")})
	})
	a.Member("GET /app/pieces/start", "editor", func(c *ctx) error {
		os, err := db.All("SELECT * FROM outlines WHERE workspace_id=? ORDER BY name", c.WSID())
		if err != nil {
			return err
		}
		return c.Render("start", Row{"Title": "New piece", "Outlines": os, "Languages": Languages})
	})
	a.Member("POST /app/pieces", "editor", func(c *ctx) error {
		b, err := brief(c.F)
		if err != nil {
			return err
		}
		blocks := []Block{{Kind: "text", About: "Opening"}, {Kind: "text", About: "What matters"}, {Kind: "ask", About: "What the reader should do"}}
		if id := (Row{"n": c.F("outline")}).I("n"); id > 0 {
			o, err := a.Record("outlines", c.WSID(), id)
			if err != nil {
				return err
			}
			if blocks, err = outline(o.S("blocks")); err != nil {
				return err
			}
		}
		facts := []Row{}
		for _, l := range strings.Split(tidy(c.F("facts")), "\n") {
			if strings.TrimSpace(l) == "" {
				continue
			}
			t, src, _ := strings.Cut(l, "|")
			f, err := factOf(t, src)
			if err != nil {
				return err
			}
			facts = append(facts, f)
		}
		if err := a.Spend(c.WSID(), "pieces", 1); err != nil {
			return err
		}
		id, err := s.create(c.WSID(), c.UID(), b, blocks, facts, c.F("private") == "1")
		if err != nil {
			a.Meter(c.WSID(), "pieces", -1)
			return err
		}
		return c.Go(fmt.Sprintf("/app/pieces/%d", id), "Your piece is on the desk.")
	})
	a.Member("GET /app/pieces/{id}", "viewer", func(c *ctx) error {
		d, p, doc, h, err := s.view(c, "text")
		if err != nil {
			return err
		}
		fs := h.checkText(doc)
		sug, err := s.suggestionsOf(doc, p.I("id"))
		if err != nil {
			return err
		}
		rem, err := db.All("SELECT r.*,COALESCE(u.name,'Somebody') AS name FROM remarks r LEFT JOIN users u ON u.id=r.user_id WHERE r.piece_id=? AND r.done=0 ORDER BY r.id", p.I("id"))
		if err != nil {
			return err
		}
		who, err := db.All("SELECT b.id,u.name FROM blocks b JOIN users u ON u.id=b.user_id WHERE b.piece_id=?", p.I("id"))
		if err != nil {
			return err
		}
		shown, words, loose := []Shown{}, 0, []Row{}
		for i, b := range doc.Blocks {
			x := Shown{Block: b, N: i + 1, First: i == 0, Last: i == len(doc.Blocks)-1, Suggestions: sug[b.ID]}
			for _, f := range fs {
				if f.Block == b.ID {
					x.Findings = append(x.Findings, f)
				}
			}
			for _, r := range rem {
				if r.I("block_id") == b.ID {
					x.Remarks = append(x.Remarks, r)
				}
			}
			for _, r := range who {
				if r.I("id") == b.ID {
					x.By = r.S("name")
				}
			}
			segs := segments(b.Text, doc.Parts)
			x.HTML, x.Words = marked(segs, x.Findings), Words(joined(segs))
			words += x.Words
			shown = append(shown, x)
		}
		for _, r := range rem {
			if !slices.ContainsFunc(doc.Blocks, func(b Block) bool { return b.ID == r.I("block_id") }) {
				loose = append(loose, r)
			}
		}
		rest := []Finding{}
		for _, f := range fs {
			if f.Block == 0 {
				rest = append(rest, f)
			}
		}
		job, err := s.jobOf(p.I("id"))
		if err != nil {
			return err
		}
		names, _ := db.All("SELECT name FROM parts WHERE workspace_id=? ORDER BY name", c.WSID())
		d["Blocks"], d["Words"], d["Findings"], d["Musts"], d["Rest"], d["Job"], d["Kinds"], d["PartNames"], d["Loose"], d["Checklist"] = shown, words, len(fs), musts(fs), rest, job, Kinds, names, loose, doc.Ask()
		return c.Render("piece", d)
	})
	a.Member("GET /app/pieces/{id}/brief", "viewer", func(c *ctx) error {
		d, _, doc, _, err := s.view(c, "brief")
		if err != nil {
			return err
		}
		d["Languages"], d["Checklist"], d["Seen"] = Languages, doc.Ask(), seen(d["P"].(Row))
		return c.Render("brief", d)
	})
	a.Member("POST /app/pieces/{id}/brief", "editor", func(c *ctx) error {
		b, err := brief(c.F)
		if err != nil {
			return err
		}
		var theirs Row
		err = s.change(c.WSID(), c.UID(), c.ID("id"), "Brief changed", func(db store, p Row) error {
			if c.F("seen") != seen(p) {
				theirs = p
				return clash{p}
			}
			return db.Run("UPDATE pieces SET title=?,reader=?,goal=?,avoid=?,message=?,lang=?,out_on=? WHERE id=?", b.S("title"), b.S("reader"), b.S("goal"), b.S("avoid"), b.S("message"), b.S("lang"), b.S("out_on"), p.I("id"))
		})
		if theirs != nil { // show the other text and keep what was typed
			d, _, _, _, err := s.view(c, "brief")
			if err != nil {
				return err
			}
			other := []Row{}
			for _, f := range briefFields {
				if theirs.S(f[0]) != b.S(f[0]) {
					other = append(other, Row{"Label": f[1], "Text": theirs.S(f[0])})
				}
			}
			typed := Row{}
			for k, v := range theirs {
				typed[k] = v
			}
			for k, v := range b {
				typed[k] = v
			}
			d["P"], d["Theirs"], d["Seen"], d["Languages"] = typed, other, seen(theirs), Languages
			c.W.WriteHeader(409)
			return c.Render("brief", d)
		}
		if err != nil {
			return err
		}
		return c.Go(s.url(c, "/brief"), "Brief saved.")
	})
	a.Member("POST /app/pieces/{id}/facts", "editor", func(c *ctx) error {
		f, err := factOf(c.F("text"), c.F("source"))
		if err != nil {
			return err
		}
		if err := s.change(c.WSID(), c.UID(), c.ID("id"), "Fact added", func(db store, p Row) error {
			if db.Int("SELECT COUNT(*) FROM facts WHERE piece_id=?", p.I("id")) >= 100 {
				return platform.UserError("A piece has up to 100 facts.")
			}
			f["piece_id"] = p.I("id")
			_, err := db.Insert("facts", f)
			return err
		}); err != nil {
			return err
		}
		return c.Go(s.url(c, "/brief#facts"), "Fact added.")
	})
	a.Member("POST /app/pieces/{id}/facts/{fact}/delete", "editor", func(c *ctx) error {
		if err := s.change(c.WSID(), c.UID(), c.ID("id"), "Fact removed", func(db store, p Row) error {
			return gone(db.Changed("DELETE FROM facts WHERE id=? AND piece_id=?", c.ID("fact"), p.I("id")))
		}); err != nil {
			return err
		}
		return c.Go(s.url(c, "/brief#facts"), "Fact removed. Its numbers and names are now marked where the text still uses them.")
	})
	a.Member("POST /app/pieces/{id}/blocks", "editor", func(c *ctx) error {
		k, about := c.F("kind"), platform.Trunc(200, oneLine(c.F("about")))
		if !kind(k) {
			return platform.UserError("Choose a kind of block.")
		}
		if wantsFakes(about) {
			return noFakes
		}
		var bid int64
		if err := s.change(c.WSID(), c.UID(), c.ID("id"), "Block added", func(db store, p Row) error {
			if db.Int("SELECT COUNT(*) FROM blocks WHERE piece_id=?", p.I("id")) >= mostBlocks {
				return platform.UserError("A piece has up to 60 blocks.")
			}
			var err error
			bid, err = db.Insert("blocks", Row{"piece_id": p.I("id"), "pos": db.Int("SELECT COALESCE(MAX(pos),0)+1 FROM blocks WHERE piece_id=?", p.I("id")), "kind": k, "about": about, "updated_at": platform.Now()})
			return err
		}); err != nil {
			return err
		}
		return c.Go(s.url(c, fmt.Sprintf("#b%d", bid)), "")
	})
	a.Member("POST /app/pieces/{id}/order", "editor", func(c *ctx) error {
		want := list(c.F("blocks"))
		if err := s.change(c.WSID(), c.UID(), c.ID("id"), "Blocks moved", func(db store, p Row) error {
			have, err := db.All("SELECT id FROM blocks WHERE piece_id=? ORDER BY pos,id", p.I("id"))
			if err != nil {
				return err
			}
			ids := []string{}
			for _, h := range have {
				ids = append(ids, h.S("id"))
			}
			if b := c.F("block"); b != "" { // one step up or down
				i := slices.Index(ids, b)
				j := i + map[bool]int{true: -1, false: 1}[c.F("to") == "up"]
				if i < 0 {
					return platform.ErrNotFound
				}
				if j < 0 || j >= len(ids) {
					return nil
				}
				ids[i], ids[j] = ids[j], ids[i]
				want = ids
			} else {
				x, y := slices.Sorted(slices.Values(ids)), slices.Sorted(slices.Values(want))
				if !slices.Equal(x, y) {
					return platform.UserError("Somebody added or removed a block in the meantime. Load the page again and move it once more.")
				}
			}
			for i, id := range want {
				if err := db.Run("UPDATE blocks SET pos=? WHERE id=? AND piece_id=?", i+1, id, p.I("id")); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
		return c.Go(s.url(c, map[bool]string{true: "#b" + c.F("block"), false: ""}[c.F("block") != ""]), "")
	})
	a.Member("POST /app/pieces/{id}/blocks/{block}", "editor", s.saveBlock)
	a.Member("POST /app/pieces/{id}/blocks/{block}/delete", "editor", func(c *ctx) error {
		if err := s.change(c.WSID(), c.UID(), c.ID("id"), "Block removed", func(db store, p Row) error {
			if r := c.F("rev"); r != "" && db.Int("SELECT COUNT(*) FROM blocks WHERE id=? AND piece_id=? AND rev=?", c.ID("block"), p.I("id"), r) == 0 {
				return platform.UserError("Somebody changed this block in the meantime. Look at it again before you remove it.")
			}
			return gone(db.Changed("DELETE FROM blocks WHERE id=? AND piece_id=?", c.ID("block"), p.I("id")))
		}); err != nil {
			return err
		}
		return c.Go(s.url(c, ""), "Block removed. The history still has it.")
	})
	// a finding knows its exact place; the replacement only happens when the block is still the same
	a.Member("POST /app/pieces/{id}/blocks/{block}/use", "editor", func(c *ctx) error {
		from, quote, instead := int(Row{"n": c.F("from")}.I("n")), c.R.FormValue("quote"), oneLine(c.F("instead"))
		if err := s.change(c.WSID(), c.UID(), c.ID("id"), "Word replaced", func(db store, p Row) error {
			b, err := db.One("SELECT * FROM blocks WHERE id=? AND piece_id=?", c.ID("block"), p.I("id"))
			if err != nil {
				return err
			}
			if b == nil {
				return platform.ErrNotFound
			}
			rs, q := []rune(b.S("text")), []rune(quote)
			if instead == "" || len(q) == 0 || from < 0 || from+len(q) > len(rs) || string(rs[from:from+len(q)]) != quote {
				return platform.UserError("The text has changed since. Look at the place again.")
			}
			return write(db, b, string(rs[:from])+instead+string(rs[from+len(q):]), true, c.UID())
		}); err != nil {
			return err
		}
		return c.Go(s.url(c, "#b"+c.R.PathValue("block")), "")
	})
	a.Member("POST /app/pieces/{id}/private", "editor", func(c *ctx) error {
		n, err := db.Changed("UPDATE pieces SET private=1-private WHERE id=? AND workspace_id=? AND user_id=?", c.ID("id"), c.WSID(), c.UID())
		if err != nil {
			return err
		}
		if n == 0 {
			if _, err := piece(db, c.WSID(), c.UID(), c.ID("id")); err != nil {
				return err
			}
			return platform.UserError("Only the author can close a piece to others.")
		}
		p, err := piece(db, c.WSID(), c.UID(), c.ID("id"))
		if err != nil {
			return err
		}
		if p.B("private") {
			_, _ = db.Run("DELETE FROM tasks WHERE piece_id=? AND user_id!=?", p.I("id"), c.UID())
			return c.Go(s.url(c, "/brief"), "Only you can open this piece now.")
		}
		return c.Go(s.url(c, "/brief"), "Everybody in the workspace can open this piece now.")
	})
	a.Member("POST /app/pieces/{id}/delete", "editor", func(c *ctx) error {
		p, err := piece(db, c.WSID(), c.UID(), c.ID("id"))
		if err != nil {
			return err
		}
		if p.I("user_id") != c.UID() && !c.Can("manager") {
			return platform.UserError("Only the author or a manager can delete a piece.")
		}
		if p.I("live_id") > 0 {
			return platform.UserError("Other systems can still read the approved text. Withdraw it first.")
		}
		if _, err := db.Run("DELETE FROM pieces WHERE id=? AND workspace_id=?", p.I("id"), c.WSID()); err != nil {
			return err
		}
		c.Audit("piece.delete", p.S("id"))
		return c.Go("/app/pieces", "Piece deleted, with its history.")
	})
}

var briefFields = [][2]string{{"title", "Title"}, {"reader", "Who reads it"}, {"goal", "What they should do"}, {"avoid", "What must not be said"}, {"message", "Pasted message"}, {"lang", "Language"}, {"out_on", "Goes out on"}}

// seen identifies the brief a person had in front of them.
func seen(p Row) string {
	all := ""
	for _, f := range briefFields {
		all += p.S(f[0]) + "\x00"
	}
	return platform.Hash(all)[:16]
}

func gone(n int64, err error) error {
	if err == nil && n == 0 {
		return platform.ErrNotFound
	}
	return err
}

// write stores the text of a block.
func write(db store, b Row, text string, byPerson bool, uid int64) error {
	if len([]rune(text)) > mostText {
		return platform.UserError("A block has up to 20,000 characters.")
	}
	return db.Run("UPDATE blocks SET text=?,by_person=?,rev=rev+1,user_id=?,updated_at=? WHERE id=?", text, byPerson, uid, platform.Now(), b.I("id"))
}

func about(b Row) string {
	if t := b.S("about"); t != "" {
		return platform.Trunc(60, t)
	}
	return platform.Trunc(40, strings.ReplaceAll(b.S("text"), "\n", " "))
}

type clash struct{ row Row }

func (clash) Error() string { return "changed in the meantime" }

// saveBlock never loses text: when somebody else was faster, both versions are shown.
func (s *service) saveBlock(c *ctx) error {
	text, purpose, k := tidy(c.F("text")), platform.Trunc(200, oneLine(c.F("about"))), c.F("kind")
	if !kind(k) {
		return platform.UserError("Choose a kind of block.")
	}
	if wantsFakes(purpose) {
		return noFakes
	}
	label := ""
	bad := s.changed(c.WSID(), c.UID(), c.ID("id"), func() string { return label }, func(db store, p Row) error {
		b, err := db.One("SELECT b.*,COALESCE(u.name,'The model') AS name FROM blocks b LEFT JOIN users u ON u.id=b.user_id WHERE b.id=? AND b.piece_id=?", c.ID("block"), p.I("id"))
		if err != nil {
			return err
		}
		if b == nil {
			return clash{}
		}
		if c.F("rev") != b.S("rev") && b.S("text") != text {
			return clash{b}
		}
		label = "Text changed: " + about(Row{"about": purpose, "text": text})
		if err := db.Run("UPDATE blocks SET about=?,kind=? WHERE id=?", purpose, k, b.I("id")); err != nil {
			return err
		}
		if b.S("text") == text {
			label = "Outline changed: " + about(Row{"about": purpose, "text": text})
			return db.Run("UPDATE blocks SET rev=rev+1 WHERE id=?", b.I("id"))
		}
		return write(db, b, text, text != "", c.UID())
	})
	if bad == locked {
		x, _ := s.a.DB.One("SELECT b.*,COALESCE(u.name,'The model') AS name FROM blocks b LEFT JOIN users u ON u.id=b.user_id WHERE b.id=? AND b.piece_id=?", c.ID("block"), c.ID("id"))
		c.W.WriteHeader(409)
		return c.Render("clash", Row{"Title": "Approved in the meantime", "Locked": true, "Piece": c.R.PathValue("id"), "Block": c.R.PathValue("block"), "Theirs": x, "Yours": text, "Diff": compare(x.S("text"), text)})
	}
	if x, ok := bad.(clash); ok {
		c.W.WriteHeader(409)
		return c.Render("clash", Row{"Title": "Two people changed this block", "Piece": c.R.PathValue("id"), "Block": c.R.PathValue("block"), "Theirs": x.row, "Yours": text, "About": purpose, "Kind": k, "Diff": compare(x.row.S("text"), text)})
	}
	if bad != nil {
		return bad
	}
	return c.Go(s.url(c, "#b"+c.R.PathValue("block")), "")
}
