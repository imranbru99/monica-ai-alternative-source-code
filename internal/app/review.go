package app

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/imranbru99/monica-ai-alternative-source-code/internal/platform"
)

func (s *service) suggest(db store, pid, bid, uid int64, origin, note string, es []Edit) error {
	if db.Int("SELECT COUNT(*) FROM suggestions WHERE piece_id=? AND status='open'", pid)+int64(len(es)) > 200 {
		return platform.UserError("This piece has 200 open suggestions. Decide on some of them first.")
	}
	for _, e := range es {
		if _, err := db.Insert("suggestions", Row{"piece_id": pid, "block_id": bid, "user_id": uid, "origin": origin, "pos": e.At, "pre": e.Pre, "before": e.Before, "after": e.After, "post": e.Post, "note": note, "created_at": platform.Now()}); err != nil {
			return err
		}
	}
	return nil
}

// open runs fn on a piece that is not locked, without counting it as a change of the text.
func (s *service) open(ws, uid, id int64, fn func(store, Row) error) error {
	return s.tx(func(db store) error {
		p, err := piece(db, ws, uid, id)
		if err != nil {
			return err
		}
		if p.S("status") == "approved" {
			return locked
		}
		return fn(db, p)
	})
}

// settings of the workspace: may an author approve alone?
func alone(db reader, ws int64) bool {
	return db.Int("SELECT alone FROM house WHERE workspace_id=?", ws) == 1
}

// mayApprove says why somebody may not approve. The author and everybody who changed the text since the last
// approval are too close to it.
func mayApprove(db reader, p Row, uid int64) (bool, string) {
	if p.I("user_id") != uid && db.Int("SELECT COUNT(*) FROM hands WHERE piece_id=? AND user_id=?", p.I("id"), uid) == 0 {
		return true, ""
	}
	if alone(db, p.I("workspace_id")) {
		return true, "You approve your own text. The history will say so."
	}
	if p.I("user_id") == uid {
		return false, "You wrote this piece. Somebody else has to approve it."
	}
	return false, "You changed this text, so somebody else has to approve it. Next time make a suggestion: it does not count as a change by you."
}

// allFindings checks the text and every version.
func (h *House) allFindings(d *Doc) ([]Finding, map[string][]Finding) {
	m := map[string][]Finding{}
	for _, v := range d.Versions {
		m[v.Channel] = h.checkVersion(d, v)
	}
	return h.checkText(d), m
}

func (s *service) reviewRoutes() {
	a, db := s.a, s.a.DB
	a.Member("POST /app/pieces/{id}/remarks", "editor", func(c *ctx) error {
		body := tidy(c.F("body"))
		if body == "" || len([]rune(body)) > 4000 {
			return platform.UserError("Write a comment of up to 4,000 characters.")
		}
		var p Row
		if err := s.tx(func(db store) error {
			var err error
			if p, err = piece(db, c.WSID(), c.UID(), c.ID("id")); err != nil {
				return err
			}
			bid := Row{"n": c.F("block")}.I("n")
			if bid > 0 && db.Int("SELECT COUNT(*) FROM blocks WHERE id=? AND piece_id=?", bid, p.I("id")) == 0 {
				return platform.UserError("That block is not there any more.")
			}
			_, err = db.Insert("remarks", Row{"piece_id": p.I("id"), "block_id": bid, "user_id": c.UID(), "body": body, "created_at": platform.Now()})
			return err
		}); err != nil {
			return err
		}
		if p.I("user_id") != c.UID() {
			a.Notify(p.I("user_id"), c.User.S("name")+" left a comment on “"+p.S("title")+"”", s.url(c, ""))
		}
		s.tell(p.I("id"), c.UID(), "New comment")
		return c.Go(s.url(c, "#b"+c.F("block")), "")
	})
	a.Member("POST /app/pieces/{id}/remarks/{remark}/done", "editor", func(c *ctx) error {
		if _, err := piece(db, c.WSID(), c.UID(), c.ID("id")); err != nil {
			return err
		}
		if err := gone(db.Changed("UPDATE remarks SET done=1 WHERE id=? AND piece_id=?", c.ID("remark"), c.ID("id"))); err != nil {
			return err
		}
		return c.Go(s.url(c, ""), "Comment settled.")
	})
	a.Member("POST /app/pieces/{id}/blocks/{block}/suggest", "editor", func(c *ctx) error {
		text, note, n := tidy(c.F("text")), platform.Trunc(400, oneLine(c.F("note"))), 0
		if len([]rune(text)) > mostText {
			return platform.UserError("A block has up to 20,000 characters.")
		}
		var p Row
		if err := s.open(c.WSID(), c.UID(), c.ID("id"), func(db store, q Row) error {
			p = q
			b, err := db.One("SELECT * FROM blocks WHERE id=? AND piece_id=?", c.ID("block"), p.I("id"))
			if err != nil {
				return err
			}
			if b == nil {
				return platform.ErrNotFound
			}
			es := edits(b.S("text"), text)
			if n = len(es); n == 0 {
				return platform.UserError("Your suggestion is the same as the text.")
			}
			return s.suggest(db, p.I("id"), b.I("id"), c.UID(), "person", note, es)
		}); err != nil {
			return err
		}
		if p.I("user_id") != c.UID() {
			a.Notify(p.I("user_id"), c.User.S("name")+" made a suggestion for “"+p.S("title")+"”", s.url(c, ""))
		}
		s.tell(p.I("id"), c.UID(), "New suggestion")
		msg := "Suggestion added."
		if n > 1 {
			msg = fmt.Sprintf("%d suggestions added. Each one can be accepted on its own.", n)
		}
		return c.Go(s.url(c, "#b"+c.R.PathValue("block")), msg)
	})
	a.Member("POST /app/pieces/{id}/suggestions/{suggestion}/accept", "editor", func(c *ctx) error {
		var bid int64
		if err := s.change(c.WSID(), c.UID(), c.ID("id"), "Suggestion accepted", func(db store, p Row) error {
			g, err := db.One("SELECT * FROM suggestions WHERE id=? AND piece_id=?", c.ID("suggestion"), p.I("id"))
			if err != nil {
				return err
			}
			if g == nil {
				return platform.ErrNotFound
			}
			if g.S("status") != "open" {
				return platform.UserError("Somebody already decided on this suggestion.")
			}
			b, err := db.One("SELECT * FROM blocks WHERE id=? AND piece_id=?", g.I("block_id"), p.I("id"))
			if err != nil {
				return err
			}
			if b == nil {
				return platform.UserError("The block of this suggestion was removed.")
			}
			bid = b.I("id")
			e := editOf(g)
			text, at := e.apply(b.S("text"))
			if at < 0 {
				return platform.UserError("The text around this suggestion has changed since. Nothing was replaced. Write it in by hand, or reject it.")
			}
			// the places of the other suggestions move along
			if err := db.Run("UPDATE suggestions SET pos=pos+? WHERE block_id=? AND status='open' AND id!=? AND pos>=?", len([]rune(e.After))-len([]rune(e.Before)), bid, g.I("id"), at+len([]rune(e.Before))); err != nil {
				return err
			}
			if err := db.Run("UPDATE suggestions SET status='accepted',decided_by=? WHERE id=?", c.UID(), g.I("id")); err != nil {
				return err
			}
			return write(db, b, text, true, c.UID())
		}); err != nil {
			return err
		}
		return c.Go(s.url(c, fmt.Sprintf("#b%d", bid)), "")
	})
	a.Member("POST /app/pieces/{id}/suggestions/{suggestion}/reject", "editor", func(c *ctx) error {
		if _, err := piece(db, c.WSID(), c.UID(), c.ID("id")); err != nil {
			return err
		}
		if err := gone(db.Changed("UPDATE suggestions SET status='rejected',decided_by=? WHERE id=? AND piece_id=? AND status='open'", c.UID(), c.ID("suggestion"), c.ID("id"))); err != nil {
			return err
		}
		return c.Go(s.url(c, ""), "Suggestion rejected.")
	})
	s.versionRoutes()

	a.Member("GET /app/pieces/{id}/review", "viewer", func(c *ctx) error {
		d, p, doc, h, err := s.view(c, "review")
		if err != nil {
			return err
		}
		text, vs := h.allFindings(doc)
		type sheet struct {
			Name, Href string
			Findings   []Finding
			Stale      bool
		}
		sheets, n := []sheet{{"Text", s.url(c, ""), text, false}}, musts(text)
		for _, v := range doc.Versions {
			sheets = append(sheets, sheet{h.channel(v.Channel).Name, s.url(c, "/versions/"+v.Channel), vs[v.Channel], v.Basis != basis(doc)})
			n += musts(vs[v.Channel])
		}
		hist, err := db.All("SELECT h.id,h.n,h.what,h.approved,h.note,h.created_at,COALESCE(u.name,'Somebody') AS name FROM history h LEFT JOIN users u ON u.id=h.user_id WHERE h.piece_id=? ORDER BY h.n DESC", p.I("id"))
		if err != nil {
			return err
		}
		links, err := db.All("SELECT l.*,COALESCE(u.name,'') AS name FROM links l LEFT JOIN users u ON u.id=l.user_id WHERE l.piece_id=? AND l.until>? ORDER BY l.id", p.I("id"), platform.Now())
		if err != nil {
			return err
		}
		may, why := mayApprove(db, p, c.UID())
		d["Sheets"], d["Musts"], d["History"], d["Links"], d["May"], d["WhyNot"], d["Checklist"] = sheets, n, hist, links, may && c.Can("manager"), why, doc.Ask()
		read := []Row{}
		for _, v := range doc.Versions {
			read = append(read, Row{"Name": h.channel(v.Channel).Name, "Title": v.Title, "HTML": htmlOf(blocksOf(fill(v.Body, doc.Parts)))})
		}
		d["HTML"], d["Read"] = htmlOf(filled(doc)), read
		d["Empty"] = strings.TrimSpace(bodyOf(doc.Blocks)) == ""
		return c.Render("review", d)
	})
	a.Member("POST /app/pieces/{id}/ask", "editor", func(c *ctx) error {
		var p Row
		if err := s.open(c.WSID(), c.UID(), c.ID("id"), func(db store, q Row) error {
			p = q
			if q.B("private") {
				return platform.UserError("Only you can open this piece. Open it to the workspace first.")
			}
			if db.Int("SELECT COUNT(*) FROM blocks WHERE piece_id=? AND text!=''", q.I("id")) == 0 {
				return platform.UserError("There is no text yet.")
			}
			return db.Run("UPDATE pieces SET status='review',asked_by=?,returned='',updated_at=? WHERE id=?", c.UID(), platform.Now(), q.I("id"))
		}); err != nil {
			return err
		}
		ms, _ := db.All("SELECT user_id FROM members WHERE workspace_id=? AND role IN('owner','manager') AND user_id!=?", c.WSID(), c.UID())
		for _, m := range ms {
			if ok, _ := mayApprove(db, p, m.I("user_id")); ok {
				a.Notify(m.I("user_id"), "“"+p.S("title")+"” waits for approval", s.url(c, "/review"))
			}
		}
		s.tell(p.I("id"), c.UID(), "Waits for approval")
		return c.Go(s.url(c, "/review"), "Waits for approval. People who can approve it were told.")
	})
	a.Member("POST /app/pieces/{id}/return", "manager", func(c *ctx) error {
		why := platform.Trunc(2000, tidy(c.F("why")))
		if why == "" {
			return platform.UserError("Say what has to change.")
		}
		var p Row
		if err := s.open(c.WSID(), c.UID(), c.ID("id"), func(db store, q Row) error {
			p = q
			return db.Run("UPDATE pieces SET status='draft',returned=?,updated_at=? WHERE id=? AND status='review'", why, platform.Now(), q.I("id"))
		}); err != nil {
			return err
		}
		for _, u := range slices.Compact([]int64{p.I("user_id"), p.I("asked_by")}) {
			if u > 0 && u != c.UID() {
				a.Notify(u, "“"+p.S("title")+"” came back with a note", s.url(c, "/review"))
			}
		}
		s.tell(p.I("id"), c.UID(), "Came back with a note")
		return c.Go(s.url(c, "/review"), "Sent back.")
	})
	a.Member("POST /app/pieces/{id}/approve", "manager", func(c *ctx) error {
		reason := platform.Trunc(1000, tidy(c.F("reason")))
		var p Row
		if err := s.tx(func(db store) error {
			var err error
			if p, err = piece(db, c.WSID(), c.UID(), c.ID("id")); err != nil {
				return err
			}
			if p.S("status") == "approved" {
				return platform.UserError("This piece is already approved.")
			}
			if c.F("rev") != p.S("rev") {
				return platform.UserError("The text changed while you were reading. Read it again, then approve.")
			}
			ok, why := mayApprove(db, p, c.UID())
			if !ok {
				return platform.UserError(why)
			}
			d, err := document(db, p)
			if err != nil {
				return err
			}
			if strings.TrimSpace(bodyOf(d.Blocks)) == "" {
				return platform.UserError("There is no text yet.")
			}
			h, err := s.house(db, c.WSID())
			if err != nil {
				return err
			}
			text, vs := h.allFindings(d)
			n := musts(text)
			for _, v := range vs {
				n += musts(v)
			}
			if n > 0 && reason == "" {
				return platform.UserError(fmt.Sprintf("%d places still break a “must”. Have them corrected, or write down why you approve anyway.", n))
			}
			note := reason
			if n == 0 {
				note = ""
			}
			if why != "" {
				note = strings.TrimSpace("Approved by the author. " + note)
			}
			id, err := record(db, p, c.UID(), "Approved", true, note)
			if err != nil {
				return err
			}
			if err := db.Run("UPDATE pieces SET status='approved',live_id=?,returned='',updated_at=? WHERE id=?", id, platform.Now(), p.I("id")); err != nil {
				return err
			}
			if err := db.Run("DELETE FROM hands WHERE piece_id=?", p.I("id")); err != nil {
				return err
			}
			if err := db.Run("UPDATE jobs SET status='stopped',error='The piece was approved.' WHERE piece_id=? AND status='running'", p.I("id")); err != nil {
				return err
			}
			return s.announce(db, "approved", p, id)
		}); err != nil {
			return err
		}
		c.Audit("piece.approve", p.S("id"))
		nudge(s.post)
		if p.I("user_id") != c.UID() {
			a.Notify(p.I("user_id"), "“"+p.S("title")+"” is approved", s.url(c, "/review"))
		}
		s.tell(p.I("id"), c.UID(), "Approved")
		return c.Go(s.url(c, "/review"), "Approved and locked.")
	})
	a.Member("POST /app/pieces/{id}/reopen", "editor", func(c *ctx) error {
		if _, err := piece(db, c.WSID(), c.UID(), c.ID("id")); err != nil {
			return err
		}
		n, err := db.Changed("UPDATE pieces SET status='draft',updated_at=? WHERE id=? AND workspace_id=? AND status='approved'", platform.Now(), c.ID("id"), c.WSID())
		if err != nil {
			return err
		}
		if n == 0 {
			return platform.UserError("This piece is not locked.")
		}
		c.Audit("piece.reopen", c.R.PathValue("id"))
		s.tell(c.ID("id"), c.UID(), "Opened again")
		return c.Go(s.url(c, ""), "Open for changes. Other systems keep reading the approved text until the next approval.")
	})
	a.Member("POST /app/pieces/{id}/withdraw", "manager", func(c *ctx) error {
		if err := s.tx(func(db store) error {
			p, err := piece(db, c.WSID(), c.UID(), c.ID("id"))
			if err != nil {
				return err
			}
			if p.I("live_id") == 0 {
				return platform.UserError("There is no approved text to withdraw.")
			}
			if err := s.announce(db, "withdrawn", p, p.I("live_id")); err != nil {
				return err
			}
			return db.Run("UPDATE pieces SET live_id=0,status='draft',updated_at=? WHERE id=?", platform.Now(), p.I("id"))
		}); err != nil {
			return err
		}
		c.Audit("piece.withdraw", c.R.PathValue("id"))
		nudge(s.post)
		return c.Go(s.url(c, "/review"), "Withdrawn. Other systems can no longer read it here. Copies they already have are theirs.")
	})
	a.Member("GET /app/pieces/{id}/history/{n}", "viewer", func(c *ctx) error {
		d, p, now, _, err := s.view(c, "review")
		if err != nil {
			return err
		}
		h, err := db.One("SELECT h.*,COALESCE(u.name,'Somebody') AS name FROM history h LEFT JOIN users u ON u.id=h.user_id WHERE h.piece_id=? AND h.n=?", p.I("id"), c.ID("n"))
		if err != nil {
			return err
		}
		if h == nil {
			return platform.ErrNotFound
		}
		then, err := readDoc(h.S("doc"))
		if err != nil {
			return err
		}
		label := "now"
		if w := (Row{"n": c.F("with")}).I("n"); w > 0 {
			o, err := db.One("SELECT doc FROM history WHERE piece_id=? AND n=?", p.I("id"), w)
			if err != nil {
				return err
			}
			if o == nil {
				return platform.ErrNotFound
			}
			if now, err = readDoc(o.S("doc")); err != nil {
				return err
			}
			label = fmt.Sprintf("state %d", w)
		}
		delete(h, "doc")
		d["H"], d["Diffs"], d["Label"] = h, differences(then, now), label
		return c.Render("state", d)
	})
	a.Member("POST /app/pieces/{id}/history/{n}/restore", "editor", func(c *ctx) error {
		if err := s.change(c.WSID(), c.UID(), c.ID("id"), "State "+c.R.PathValue("n")+" restored", func(db store, p Row) error {
			h, err := db.One("SELECT doc FROM history WHERE piece_id=? AND n=?", p.I("id"), c.ID("n"))
			if err != nil {
				return err
			}
			if h == nil {
				return platform.ErrNotFound
			}
			d, err := readDoc(h.S("doc"))
			if err != nil {
				return err
			}
			return restore(db, p, d, c.UID())
		}); err != nil {
			return err
		}
		return c.Go(s.url(c, ""), "Restored. The state before it is still in the history.")
	})
	a.Member("POST /app/pieces/{id}/links", "editor", func(c *ctx) error {
		p, err := piece(db, c.WSID(), c.UID(), c.ID("id"))
		if err != nil {
			return err
		}
		days := Row{"n": c.F("days")}.I("n")
		if days < 1 || days > 90 {
			return platform.UserError("A reading link is valid for 1 to 90 days.")
		}
		if db.Int("SELECT COUNT(*) FROM links WHERE piece_id=? AND until>?", p.I("id"), platform.Now()) >= 20 {
			return platform.UserError("This piece has 20 reading links. End one first.")
		}
		t := platform.Token(24)
		if _, err := db.Insert("links", Row{"piece_id": p.I("id"), "user_id": c.UID(), "hash": platform.Hash(t), "tail": t[len(t)-4:], "until": platform.Now() + days*86400, "created_at": platform.Now()}); err != nil {
			return err
		}
		c.Audit("piece.link", p.S("id"))
		return c.Render("once", Row{"Title": "Reading link", "Value": a.Cfg.BaseURL + "/read/" + t, "Back": s.url(c, "/review"), "Text": fmt.Sprintf("Whoever has this link can read the present text and its versions for %d days, without comments, facts or history. Copy it now: it is not shown again.", days)})
	})
	a.Member("POST /app/pieces/{id}/links/{link}/end", "editor", func(c *ctx) error {
		if _, err := piece(db, c.WSID(), c.UID(), c.ID("id")); err != nil {
			return err
		}
		if err := gone(db.Changed("DELETE FROM links WHERE id=? AND piece_id=?", c.ID("link"), c.ID("id"))); err != nil {
			return err
		}
		return c.Go(s.url(c, "/review"), "The link no longer works.")
	})
	a.Public("GET /read/{token}", func(c *ctx) error {
		if !a.Allow("read:"+c.IP(), 60, time.Minute) {
			return platform.UserError("Too many requests. Wait a minute.")
		}
		p, err := db.One("SELECT p.* FROM links l JOIN pieces p ON p.id=l.piece_id JOIN workspaces w ON w.id=p.workspace_id WHERE l.hash=? AND l.until>? AND w.status='active'", platform.Hash(c.R.PathValue("token")), platform.Now())
		if err != nil {
			return err
		}
		if p == nil {
			return platform.ErrNotFound
		}
		d, err := document(db, p)
		if err != nil {
			return err
		}
		c.W.Header().Set("X-Robots-Tag", "noindex, nofollow")
		c.W.Header().Set("Referrer-Policy", "no-referrer")
		c.W.Header().Set("Cache-Control", "no-store")
		vs := []Row{}
		for _, v := range d.Versions {
			ch, _ := channel(v.Channel)
			vs = append(vs, Row{"Name": ch.Name, "Title": v.Title, "HTML": htmlOf(blocksOf(fill(v.Body, d.Parts)))})
		}
		return c.Render("read", Row{"Title": d.Title, "HTML": htmlOf(filled(d)), "Versions": vs, "Approved": p.S("status") == "approved"})
	})
}

type versionOffer struct {
	Title  string `json:"title"`
	Body   string `json:"body"`
	Origin string `json:"origin"`
	Basis  string `json:"basis"`
	Left   string `json:"left"`
}

// putVersion stores a made version, or offers it when a person has worked on the present one.
func putVersion(db store, pid int64, v Version, left []string) (bool, error) {
	old, err := db.One("SELECT * FROM versions WHERE piece_id=? AND channel=?", pid, v.Channel)
	if err != nil {
		return false, err
	}
	rest := strings.Join(left, "\n")
	if old == nil {
		_, err := db.Insert("versions", Row{"piece_id": pid, "channel": v.Channel, "title": v.Title, "body": v.Body, "origin": v.Origin, "basis": v.Basis, "left_out": rest, "rev": db.Int("SELECT rev FROM pieces WHERE id=?", pid)})
		return false, err
	}
	if !old.B("by_person") {
		return false, db.Run("UPDATE versions SET title=?,body=?,origin=?,basis=?,left_out=?,offer='',rev=rev+1 WHERE id=?", v.Title, v.Body, v.Origin, v.Basis, rest, old.I("id"))
	}
	b, err := json.Marshal(versionOffer{v.Title, v.Body, v.Origin, v.Basis, rest})
	if err != nil {
		return false, err
	}
	return true, db.Run("UPDATE versions SET offer=? WHERE id=?", string(b), old.I("id"))
}

func (s *service) versionRoutes() {
	a, db := s.a, s.a.DB
	a.Member("GET /app/pieces/{id}/versions", "viewer", func(c *ctx) error {
		d, _, doc, h, err := s.view(c, "versions")
		if err != nil {
			return err
		}
		out := []Row{}
		for _, ch := range Channels {
			ch = h.channel(ch.Key)
			r := Row{"Ch": ch}
			for _, v := range doc.Versions {
				if v.Channel == ch.Key {
					body := fill(v.Body, doc.Parts)
					r["V"], r["Count"], r["Stale"] = v, measure(ch.Unit, body), v.Basis != basis(doc)
					r["Musts"], r["Start"] = musts(h.checkVersion(doc, v)), platform.Trunc(180, strings.ReplaceAll(body, "\n", " "))
				}
			}
			out = append(out, r)
		}
		d["Channels"] = out
		return c.Render("versions", d)
	})
	a.Member("GET /app/pieces/{id}/versions/{channel}", "viewer", func(c *ctx) error {
		d, p, doc, h, err := s.view(c, "versions")
		if err != nil {
			return err
		}
		if _, ok := channel(c.R.PathValue("channel")); !ok {
			return platform.ErrNotFound
		}
		ch := h.channel(c.R.PathValue("channel"))
		r, err := db.One("SELECT * FROM versions WHERE piece_id=? AND channel=?", p.I("id"), ch.Key)
		if err != nil {
			return err
		}
		d["Ch"] = ch
		if r == nil {
			d["Tabs"] = Channels
			return c.Render("version", d)
		}
		v := Version{Channel: ch.Key, Title: r.S("title"), Body: r.S("body")}
		fs := h.checkVersion(doc, v)
		segs := segments(v.Body, doc.Parts)
		body := joined(segs)
		in, rest := []Finding{}, []Finding{}
		for _, f := range fs {
			if f.To > 0 && f.Block == 0 {
				in = append(in, f)
			} else {
				rest = append(rest, f)
			}
		}
		if o := r.S("offer"); o != "" {
			var n versionOffer
			if json.Unmarshal([]byte(o), &n) == nil {
				d["Offer"], d["OfferTitle"], d["OfferDiff"] = n, compare(r.S("title"), n.Title), compare(r.S("body"), n.Body)
			}
		}
		job, err := s.jobOf(p.I("id"))
		if err != nil {
			return err
		}
		d["V"], d["HTML"], d["In"], d["Rest"], d["Findings"], d["Tabs"], d["Job"] = r, marked(segs, in), in, rest, fs, Channels, job
		d["Count"], d["TitleCount"], d["Stale"] = measure(ch.Unit, body), Characters(v.Title), r.S("basis") != basis(doc)
		if l := r.S("left_out"); l != "" {
			d["LeftOut"] = strings.Split(l, "\n")
		}
		return c.Render("version", d)
	})
	a.Member("POST /app/pieces/{id}/versions/{channel}/make", "editor", func(c *ctx) error {
		ch, ok := channel(c.R.PathValue("channel"))
		if !ok {
			return platform.ErrNotFound
		}
		offered, cut := false, 0
		if err := s.change(c.WSID(), c.UID(), c.ID("id"), ch.Name+" made by rules", func(db store, p Row) error {
			d, err := document(db, p)
			if err != nil {
				return err
			}
			if strings.TrimSpace(bodyOf(d.Blocks)) == "" {
				return platform.UserError("Write some text first. A version is made from it.")
			}
			if ch.Key == "reply" && d.Message == "" {
				return platform.UserError("Paste the message you answer into the brief first.")
			}
			h, err := s.house(db, c.WSID())
			if err != nil {
				return err
			}
			v, left := h.shape(d, ch.Key)
			cut = len(left)
			offered, err = putVersion(db, p.I("id"), v, left)
			return err
		}); err != nil {
			return err
		}
		msg := ch.Name + " made from your own sentences."
		if cut > 0 {
			msg += fmt.Sprintf(" %d did not fit and are listed below.", cut)
		}
		if offered {
			msg = "You have worked on this version, so nothing was replaced. Compare the new one below."
		}
		return c.Go(s.url(c, "/versions/"+ch.Key), msg)
	})
	a.Member("POST /app/pieces/{id}/versions/{channel}", "editor", func(c *ctx) error {
		ch, ok := channel(c.R.PathValue("channel"))
		if !ok {
			return platform.ErrNotFound
		}
		title, body := oneLine(c.F("title")), tidy(c.F("body"))
		if len([]rune(title)) > 300 || len([]rune(body)) > mostText {
			return platform.UserError("This text is too long.")
		}
		err := s.change(c.WSID(), c.UID(), c.ID("id"), ch.Name+" changed", func(db store, p Row) error {
			r, err := db.One("SELECT * FROM versions WHERE piece_id=? AND channel=?", p.I("id"), ch.Key)
			if err != nil {
				return err
			}
			if r == nil {
				d, err := document(db, p)
				if err != nil {
					return err
				}
				_, err = db.Insert("versions", Row{"piece_id": p.I("id"), "channel": ch.Key, "title": title, "body": body, "origin": "hand", "by_person": 1, "basis": basis(d), "rev": p.I("rev")})
				return err
			}
			if c.F("rev") != r.S("rev") && (r.S("title") != title || r.S("body") != body) {
				return clash{r}
			}
			return db.Run("UPDATE versions SET title=?,body=?,by_person=1,rev=rev+1 WHERE id=?", title, body, r.I("id"))
		})
		if x, ok := err.(clash); ok {
			c.W.WriteHeader(409)
			return c.Render("clash", Row{"Title": "Two people changed this version", "Piece": c.R.PathValue("id"), "Channel": ch.Key, "Theirs": x.row, "TheirTitle": x.row.S("title"), "YourTitle": title, "Yours": body, "Diff": compare(x.row.S("body"), body)})
		}
		if err != nil {
			return err
		}
		return c.Go(s.url(c, "/versions/"+ch.Key), "Saved.")
	})
	a.Member("POST /app/pieces/{id}/versions/{channel}/offer", "editor", func(c *ctx) error {
		ch, ok := channel(c.R.PathValue("channel"))
		if !ok {
			return platform.ErrNotFound
		}
		take := c.F("do") == "take"
		if err := s.change(c.WSID(), c.UID(), c.ID("id"), ch.Name+map[bool]string{true: ": new version taken", false: ": new version dropped"}[take], func(db store, p Row) error {
			r, err := db.One("SELECT * FROM versions WHERE piece_id=? AND channel=?", p.I("id"), ch.Key)
			if err != nil {
				return err
			}
			if r == nil || r.S("offer") == "" {
				return platform.UserError("There is nothing to decide any more.")
			}
			if !take {
				return db.Run("UPDATE versions SET offer='' WHERE id=?", r.I("id"))
			}
			if c.F("rev") != r.S("rev") {
				return platform.UserError("This version changed in the meantime. Compare it once more.")
			}
			var o versionOffer
			if err := json.Unmarshal([]byte(r.S("offer")), &o); err != nil {
				return err
			}
			return db.Run("UPDATE versions SET title=?,body=?,origin=?,basis=?,left_out=?,by_person=0,offer='',rev=rev+1 WHERE id=?", o.Title, o.Body, o.Origin, o.Basis, o.Left, r.I("id"))
		}); err != nil {
			return err
		}
		return c.Go(s.url(c, "/versions/"+ch.Key), map[bool]string{true: "New version taken.", false: "Your version stays."}[take])
	})
	a.Member("POST /app/pieces/{id}/versions/{channel}/delete", "editor", func(c *ctx) error {
		ch, ok := channel(c.R.PathValue("channel"))
		if !ok {
			return platform.ErrNotFound
		}
		if err := s.change(c.WSID(), c.UID(), c.ID("id"), ch.Name+" removed", func(db store, p Row) error {
			return gone(db.Changed("DELETE FROM versions WHERE piece_id=? AND channel=?", p.I("id"), ch.Key))
		}); err != nil {
			return err
		}
		return c.Go(s.url(c, "/versions"), ch.Name+" removed.")
	})
}

// Difference is one changed field between two states.
type Difference struct {
	Name    string
	Changes []Change
	Moved   bool
}

func differences(a, b *Doc) []Difference {
	out := []Difference{}
	add := func(name, x, y string) {
		if x != y {
			out = append(out, Difference{Name: name, Changes: compare(x, y)})
		}
	}
	add("Title", a.Title, b.Title)
	add("Who reads it", a.Reader, b.Reader)
	add("What they should do", a.Goal, b.Goal)
	add("What must not be said", a.Avoid, b.Avoid)
	add("Pasted message", a.Message, b.Message)
	add("Goes out on", a.OutOn, b.OutOn)
	facts := func(d *Doc) string {
		l := []string{}
		for _, f := range d.Facts {
			l = append(l, f.Text+" ("+f.Source+")")
		}
		return strings.Join(l, "\n")
	}
	add("Facts", facts(a), facts(b))
	name := func(x Block) string {
		if x.About != "" {
			return x.About
		}
		return "Block (" + x.Kind + ")"
	}
	old, order := map[int64]Block{}, []int64{}
	for _, x := range a.Blocks {
		old[x.ID] = x
	}
	for _, y := range b.Blocks {
		x, ok := old[y.ID]
		if ok {
			order = append(order, y.ID)
			delete(old, y.ID)
		}
		add(name(y), fill(x.Text, a.Parts), fill(y.Text, b.Parts))
	}
	before := []int64{}
	for _, x := range a.Blocks {
		if slices.Contains(order, x.ID) {
			before = append(before, x.ID)
		} else {
			add(name(x), fill(x.Text, a.Parts), "")
		}
	}
	if !slices.Equal(before, order) {
		out = append(out, Difference{Name: "The order of the blocks", Moved: true})
	}
	for _, c := range Channels {
		get := func(d *Doc) string {
			for _, v := range d.Versions {
				if v.Channel == c.Key {
					return strings.TrimSpace(v.Title + "\n\n" + fill(v.Body, d.Parts))
				}
			}
			return ""
		}
		add(c.Name, get(a), get(b))
	}
	return out
}

// restore writes an old state back. Blocks that still exist keep their number, so comments stay with them.
func restore(db store, p Row, d *Doc, uid int64) error {
	id := p.I("id")
	if err := db.Run("UPDATE pieces SET title=?,reader=?,goal=?,avoid=?,message=?,lang=?,out_on=? WHERE id=?", d.Title, d.Reader, d.Goal, d.Avoid, d.Message, d.Lang, d.OutOn, id); err != nil {
		return err
	}
	if err := db.Run("DELETE FROM facts WHERE piece_id=?", id); err != nil {
		return err
	}
	for _, f := range d.Facts {
		if _, err := db.Insert("facts", Row{"piece_id": id, "text": f.Text, "source": f.Source}); err != nil {
			return err
		}
	}
	have, err := db.All("SELECT * FROM blocks WHERE piece_id=?", id)
	if err != nil {
		return err
	}
	for i, b := range d.Blocks {
		r := Row{"piece_id": id, "pos": i + 1, "kind": b.Kind, "about": b.About, "text": b.Text, "by_person": b.ByPerson, "user_id": uid, "updated_at": platform.Now()}
		j := slices.IndexFunc(have, func(h Row) bool { return h.I("id") == b.ID })
		if j < 0 {
			if _, err := db.Insert("blocks", r); err != nil {
				return err
			}
			continue
		}
		if err := db.Run("UPDATE blocks SET pos=?,kind=?,about=?,text=?,by_person=?,rev=rev+1,user_id=?,updated_at=? WHERE id=?", i+1, b.Kind, b.About, b.Text, b.ByPerson, uid, platform.Now(), b.ID); err != nil {
			return err
		}
		have = slices.Delete(have, j, j+1)
	}
	for _, h := range have {
		if err := db.Run("DELETE FROM blocks WHERE id=?", h.I("id")); err != nil {
			return err
		}
	}
	// revisions go on counting, so that a page opened before the restore cannot overwrite it
	top := max(p.I("rev"), db.Int("SELECT COALESCE(MAX(rev),0) FROM versions WHERE piece_id=?", id))
	if err := db.Run("DELETE FROM versions WHERE piece_id=?", id); err != nil {
		return err
	}
	for _, v := range d.Versions {
		if _, err := db.Insert("versions", Row{"piece_id": id, "channel": v.Channel, "title": v.Title, "body": v.Body, "origin": v.Origin, "basis": v.Basis, "by_person": v.ByPerson, "rev": top + 1}); err != nil {
			return err
		}
	}
	return nil
}
