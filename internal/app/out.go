package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/monica-ai-alternative-source-code/internal/agent"
	"github.com/imranbru99/monica-ai-alternative-source-code/internal/platform"
)

// filled returns the blocks with their reusable parts written out.
func filled(d *Doc) []Block {
	out := []Block{}
	for _, b := range d.Blocks {
		b.Text = strings.TrimSpace(fill(b.Text, d.Parts))
		if b.Text != "" {
			out = append(out, b)
		}
	}
	return out
}

func paragraphs(s string) []string {
	out := []string{}
	for _, p := range strings.Split(s, "\n\n") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func htmlOf(bs []Block) template.HTML {
	var b strings.Builder
	esc := template.HTMLEscapeString
	for _, x := range bs {
		switch x.Kind {
		case "heading":
			b.WriteString("<h2>" + esc(oneLine(x.Text)) + "</h2>\n")
		case "list":
			b.WriteString("<ul>\n")
			for _, i := range items(x.Text) {
				b.WriteString("<li>" + esc(i) + "</li>\n")
			}
			b.WriteString("</ul>\n")
		default:
			open, end := "<p>", "</p>\n"
			if x.Kind == "quote" {
				open, end = "<blockquote><p>", "</p></blockquote>\n"
			} else if x.Kind == "ask" {
				open, end = "<p><strong>", "</strong></p>\n"
			}
			for _, p := range paragraphs(x.Text) {
				b.WriteString(open + strings.ReplaceAll(esc(p), "\n", "<br>\n") + end)
			}
		}
	}
	return template.HTML(b.String())
}

var mdSigns = strings.NewReplacer(`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`, "&", `&amp;`, "|", `\|`, "~", `\~`)

func mdLine(s string) string {
	s = mdSigns.Replace(strings.TrimSpace(s))
	if s != "" && strings.ContainsRune("#+-=", rune(s[0])) {
		return `\` + s
	}
	if i := strings.IndexAny(s, ".)"); i > 0 && strings.Trim(s[:i], "0123456789") == "" {
		return s[:i] + `\` + s[i:]
	}
	return s
}

func markdownOf(title string, bs []Block) string {
	out := []string{}
	if title != "" {
		out = append(out, "# "+mdSigns.Replace(oneLine(title)))
	}
	lines := func(s, before string) string {
		ls := strings.Split(s, "\n")
		for i := range ls {
			ls[i] = before + mdLine(ls[i])
		}
		return strings.Join(ls, "  \n")
	}
	for _, x := range bs {
		switch x.Kind {
		case "heading":
			out = append(out, "## "+mdSigns.Replace(oneLine(x.Text)))
		case "list":
			l := []string{}
			for _, i := range items(x.Text) {
				l = append(l, "- "+mdLine(i))
			}
			out = append(out, strings.Join(l, "\n"))
		case "quote":
			out = append(out, lines(x.Text, "> "))
		default:
			for _, p := range paragraphs(x.Text) {
				if x.Kind == "ask" {
					p = "**" + mdSigns.Replace(oneLine(p)) + "**"
				} else {
					p = lines(p, "")
				}
				out = append(out, p)
			}
		}
	}
	return strings.Join(out, "\n\n") + "\n"
}

func plainOf(title string, bs []Block) string {
	out := []string{}
	if title != "" {
		out = append(out, oneLine(title))
	}
	for _, x := range bs {
		switch x.Kind {
		case "list":
			out = append(out, "- "+strings.Join(items(x.Text), "\n- "))
		case "heading":
			out = append(out, oneLine(x.Text))
		default:
			out = append(out, strings.TrimSpace(x.Text))
		}
	}
	return strings.Join(out, "\n\n") + "\n"
}

func page(title, lang string, bs []Block) string {
	code := map[string]string{"English": "en", "German": "de", "French": "fr", "Spanish": "es", "Italian": "it", "Portuguese": "pt", "Dutch": "nl", "Bengali": "bn"}[lang]
	if code != "" {
		code = ` lang="` + code + `"`
	}
	t := template.HTMLEscapeString(oneLine(title))
	h := ""
	if t != "" {
		h = "<h1>" + t + "</h1>\n"
	}
	return "<!DOCTYPE html>\n<html" + code + ">\n<head>\n<meta charset=\"utf-8\">\n<title>" + t + "</title>\n</head>\n<body>\n" + h + string(htmlOf(bs)) + "</body>\n</html>\n"
}

// encoded writes other scripts in short pieces that never cut a letter.
func encoded(s string) string {
	out, cur := []string{}, ""
	add := func() { out = append(out, "=?utf-8?b?"+base64.StdEncoding.EncodeToString([]byte(cur))+"?=") }
	for _, r := range s {
		if len(cur)+len(string(r)) > 39 {
			add()
			cur = ""
		}
		cur += string(r)
	}
	add()
	return strings.Join(out, "\r\n ")
}

// header writes a mail header that cannot be broken out of and is folded into short lines.
func header(name, value string) string {
	v := strings.ReplaceAll(oneLine(value), "=?", "= ?") // plain text must not look encoded
	if strings.IndexFunc(v, func(r rune) bool { return r > 126 }) >= 0 {
		return name + ": " + encoded(v) + "\r\n"
	}
	line, out := name+":", ""
	for _, w := range strings.Fields(v) {
		if len(line)+1+len(w) > 76 && line != name+":" {
			out += line + "\r\n"
			line = ""
		}
		line += " " + w
	}
	return out + line + "\r\n"
}

func b64(s string) string {
	e, out := base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(s, "\n", "\r\n"))), ""
	for len(e) > 76 {
		out, e = out+e[:76]+"\r\n", e[76:]
	}
	return out + e + "\r\n"
}

// mailOf writes an email file that a mail program opens as a new message.
func mailOf(from, address, subject, lang string, bs []Block, at time.Time) string {
	cut := "blotter-" + platform.Token(12)
	name, addr := oneLine(from), mail.Address{Address: strings.Join(strings.Fields(address), "")}
	if strings.IndexFunc(name, func(r rune) bool { return r > 126 }) >= 0 {
		name = encoded(name) + "\r\n "
	} else if name != "" {
		name = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(strings.ReplaceAll(name, "=?", "= ?")) + `" `
	}
	return "From: " + name + addr.String() + "\r\n" + header("Subject", subject) +
		"Date: " + at.Format(time.RFC1123Z) + "\r\nX-Unsent: 1\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=\"" + cut + "\"\r\n\r\n" +
		"--" + cut + "\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" + b64(plainOf("", bs)) +
		"--" + cut + "\r\nContent-Type: text/html; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" + b64(page("", lang, bs)) +
		"--" + cut + "--\r\n"
}

func fileName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if n := b.Len(); n > 0 && b.String()[n-1] != '-' {
			b.WriteByte('-')
		}
	}
	n := strings.Trim(b.String(), "-")
	if len(n) > 60 {
		n = strings.Trim(n[:60], "-")
	}
	if n == "" {
		return "text"
	}
	return n
}

// part picks the text of a piece or of one channel.
func (d *Doc) pick(what string) (string, []Block, bool) {
	if what == "" || what == "text" {
		return d.Title, filled(d), true
	}
	for _, v := range d.Versions {
		if v.Channel == what {
			return v.Title, blocksOf(fill(v.Body, d.Parts)), true
		}
	}
	return "", nil, false
}

// approved is what other systems get. It holds the text and nothing from the brief, the facts or the comments.
func approved(p, h Row, by string) (Row, error) {
	d, err := readDoc(h.S("doc"))
	if err != nil {
		return nil, err
	}
	form := func(what string) Row {
		t, bs, _ := d.pick(what)
		return Row{"title": t, "plain": plainOf("", bs), "markdown": markdownOf("", bs), "html": string(htmlOf(bs))}
	}
	chs := Row{}
	for _, v := range d.Versions {
		chs[v.Channel] = form(v.Channel)
	}
	return Row{"id": p.I("id"), "title": d.Title, "language": d.Lang, "planned_for": d.OutOn, "approval": h.I("id"), "approved_at": time.Unix(h.I("created_at"), 0).UTC().Format(time.RFC3339), "approved_by": by, "text": form(""), "channels": chs}, nil
}

const approvedSelect = "SELECT p.id,h.id AS hid,h.doc,h.created_at,COALESCE(u.name,'') AS name FROM pieces p JOIN history h ON h.id=p.live_id LEFT JOIN users u ON u.id=h.user_id WHERE p.workspace_id=? AND (p.private=0 OR p.user_id=?)"

func approvedRow(r Row) (Row, error) {
	return approved(Row{"id": r.I("id")}, Row{"id": r.I("hid"), "doc": r.S("doc"), "created_at": r.I("created_at")}, r.S("name"))
}

// announce prepares the signed requests to other systems, in the transaction of the approval.
func (s *service) announce(db store, event string, p Row, snap int64) error {
	if p.B("private") {
		return nil
	}
	os, err := db.All("SELECT * FROM outlets WHERE workspace_id=? AND active=1", p.I("workspace_id"))
	if err != nil || len(os) == 0 {
		return err
	}
	data := Row{"id": p.I("id"), "approval": snap}
	if event == "approved" {
		h, err := db.One("SELECT h.*,COALESCE(u.name,'') AS name FROM history h LEFT JOIN users u ON u.id=h.user_id WHERE h.id=?", snap)
		if err != nil {
			return err
		}
		if data, err = approved(p, h, h.S("name")); err != nil {
			return err
		}
	}
	for _, o := range os {
		if err := prepare(db, o, p.I("id"), event, snap, data); err != nil {
			return err
		}
	}
	return nil
}

func prepare(db store, o Row, pid int64, event string, snap int64, data Row) error {
	key := platform.Token(16)
	b, err := json.Marshal(Row{"event": event, "delivery": key, "piece": data})
	if err != nil {
		return err
	}
	r := Row{"workspace_id": o.I("workspace_id"), "outlet_id": o.I("id"), "event": event, "snap": snap, "key": key, "body": string(b), "created_at": platform.Now()}
	if pid > 0 {
		r["piece_id"] = pid
	}
	_, err = db.Insert("deliveries", r)
	return err
}

var waits = []int64{60, 300, 1800, 7200, 43200}

func sign(secret, at, body string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(at + "." + body))
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// deliver sends what is due. A repeated attempt has the same key and the same body, so the other side can tell.
func (s *service) deliver(bg context.Context) {
	db := s.a.DB
	ds, err := db.All("SELECT d.*,o.address,o.secret FROM deliveries d JOIN outlets o ON o.id=d.outlet_id WHERE d.status='waiting' AND d.next_at<=? AND o.active=1 ORDER BY d.id LIMIT 20", platform.Now())
	if err != nil {
		return
	}
	done := make(chan struct{})
	for _, d := range ds {
		go func() {
			defer func() { done <- struct{}{} }()
			n, err := db.Changed("UPDATE deliveries SET status='sending',tries=tries+1 WHERE id=? AND status='waiting'", d.I("id"))
			if err != nil || n == 0 {
				return
			}
			tries := d.I("tries") + 1
			status, note, again := s.send(bg, d)
			if bg.Err() != nil {
				return
			}
			if status != "done" && again && int(tries) <= len(waits) {
				_, _ = db.Run("UPDATE deliveries SET status='waiting',note=?,next_at=? WHERE id=?", note, platform.Now()+waits[tries-1], d.I("id"))
				return
			}
			_, _ = db.Run("UPDATE deliveries SET status=?,note=? WHERE id=?", status, note, d.I("id"))
			if status == "failed" {
				s.a.NotifyWorkspace(d.I("workspace_id"), "manager", "An approved text could not be delivered", "/app/outlets")
			}
		}()
	}
	for range ds {
		<-done
	}
}

func (s *service) send(bg context.Context, d Row) (status, note string, again bool) {
	c, stop := context.WithTimeout(bg, 20*time.Second)
	defer stop()
	body := d.S("body")
	r, err := http.NewRequestWithContext(c, "POST", d.S("address"), bytes.NewReader([]byte(body)))
	if err != nil {
		return "failed", "The address cannot be used.", false
	}
	at := strconv.FormatInt(platform.Now(), 10)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("User-Agent", "Blotter")
	r.Header.Set("Idempotency-Key", d.S("key"))
	r.Header.Set("X-Blotter-Time", at)
	r.Header.Set("X-Blotter-Signature", sign(s.a.Open(d.S("secret")), at, body))
	cl := *agent.Client(s.a.Cfg.AllowPrivateNet, 20*time.Second)
	cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := cl.Do(r)
	if err != nil {
		return "failed", "No answer. The address may be wrong, not reachable, or inside a private network.", true
	}
	defer func() { _ = res.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	switch n := res.StatusCode; {
	case n >= 200 && n < 300:
		return "done", fmt.Sprintf("Accepted with status %d.", n), false
	case n == 408 || n == 409 || n == 425 || n == 429 || n >= 500:
		return "failed", fmt.Sprintf("Refused with status %d.", n), true
	default:
		return "failed", fmt.Sprintf("Refused with status %d. Correct the address and send it again.", n), false
	}
}

func (s *service) outRoutes() {
	a, db := s.a, s.a.DB
	a.Member("GET /app/pieces/{id}/export", "viewer", func(c *ctx) error {
		p, err := piece(db, c.WSID(), c.UID(), c.ID("id"))
		if err != nil {
			return err
		}
		d, err := document(db, p)
		if err != nil {
			return err
		}
		if c.F("of") == "approved" {
			h, err := db.One("SELECT doc FROM history WHERE id=?", p.I("live_id"))
			if err != nil {
				return err
			}
			if h == nil {
				return platform.UserError("There is no approved text.")
			}
			if d, err = readDoc(h.S("doc")); err != nil {
				return err
			}
		}
		title, bs, ok := d.pick(c.F("what"))
		if !ok {
			return platform.ErrNotFound
		}
		as, out, typ := c.F("as"), "", ""
		switch as {
		case "html":
			out, typ = page(title, d.Lang, bs), "text/html; charset=utf-8"
		case "md":
			out, typ = markdownOf(title, bs), "text/markdown; charset=utf-8"
		case "txt":
			out, typ = plainOf(title, bs), "text/plain; charset=utf-8"
		case "eml":
			out, typ = mailOf(c.User.S("name"), c.User.S("email"), title, d.Lang, bs, time.Now()), "message/rfc822"
		default:
			return platform.UserError("Choose html, md, txt or eml.")
		}
		name := fileName(d.Title)
		if w := c.F("what"); w != "" && w != "text" {
			name += "-" + w
		}
		c.W.Header().Set("Content-Type", typ)
		c.W.Header().Set("X-Content-Type-Options", "nosniff")
		c.W.Header().Set("Content-Disposition", `attachment; filename="`+name+"."+as+`"`)
		_, err = io.WriteString(c.W, out)
		return err
	})
	a.Member("GET /app/outlets", "manager", func(c *ctx) error {
		os, err := db.All("SELECT id,name,address,active,created_at FROM outlets WHERE workspace_id=? ORDER BY id", c.WSID())
		if err != nil {
			return err
		}
		for _, o := range os {
			if u, err := url.Parse(o.S("address")); err == nil {
				o["Host"] = u.Host // the rest of an address can hold a secret
			}
		}
		ds, err := db.All("SELECT d.id,d.event,d.status,d.tries,d.next_at,d.note,d.created_at,o.name,p.title,p.private,p.user_id,p.id AS piece FROM deliveries d JOIN outlets o ON o.id=d.outlet_id LEFT JOIN pieces p ON p.id=d.piece_id WHERE d.workspace_id=? ORDER BY d.id DESC LIMIT 50", c.WSID())
		if err != nil {
			return err
		}
		for _, d := range ds {
			if d.B("private") && d.I("user_id") != c.UID() {
				d["title"], d["piece"] = "A closed piece", nil
			}
		}
		live := db.Int("SELECT COUNT(*) FROM pieces WHERE workspace_id=? AND live_id>0", c.WSID())
		return c.Render("outlets", Row{"Title": "Where texts go", "Rows": os, "Deliveries": ds, "LiveCount": live, "Base": a.Cfg.BaseURL})
	})
	a.Member("POST /app/outlets", "manager", func(c *ctx) error {
		name, address := platform.Trunc(80, oneLine(c.F("name"))), c.F("address")
		u, err := url.Parse(address)
		if err != nil || u.Host == "" || u.User != nil || len(address) > 1000 || u.Scheme != "https" && (u.Scheme != "http" || !a.Cfg.AllowPrivateNet) {
			return platform.UserError("Enter a complete address that starts with https://.")
		}
		if name == "" {
			return platform.UserError("Give the system a name.")
		}
		if db.Int("SELECT COUNT(*) FROM outlets WHERE workspace_id=?", c.WSID()) >= 20 {
			return platform.UserError("A workspace has up to 20 systems.")
		}
		secret := "blot_" + platform.Token(24)
		if _, err := db.Insert("outlets", Row{"workspace_id": c.WSID(), "name": name, "address": address, "secret": a.Seal(secret), "created_at": platform.Now()}); err != nil {
			return err
		}
		c.Audit("outlet.add", name)
		return c.Render("once", Row{"Title": "Signing secret", "Value": secret, "Back": "/app/outlets", "Text": "The other system needs this secret to check that a request comes from here. Copy it now: it is not shown again."})
	})
	a.Member("POST /app/outlets/{id}/{do}", "manager", func(c *ctx) error {
		o, err := a.Record("outlets", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		switch c.R.PathValue("do") {
		case "test":
			if !a.Allow(fmt.Sprintf("outlet:%d", c.WSID()), 20, time.Hour) {
				return platform.UserError("That was the 20th test in an hour. Wait a little.")
			}
			if err := s.tx(func(db store) error {
				return prepare(db, o, 0, "test", 0, Row{"title": "This is a test from Blotter"})
			}); err != nil {
				return err
			}
			nudge(s.post)
			return c.Go("/app/outlets", "Test on its way. The result appears below.")
		case "pause":
			if _, err := db.Run("UPDATE outlets SET active=1-active WHERE id=?", o.I("id")); err != nil {
				return err
			}
			return c.Go("/app/outlets", "Saved.")
		case "delete":
			if _, err := db.Run("DELETE FROM outlets WHERE id=?", o.I("id")); err != nil {
				return err
			}
			c.Audit("outlet.delete", o.S("name"))
			return c.Go("/app/outlets", "Removed.")
		}
		return platform.ErrNotFound
	})
	a.Member("POST /app/deliveries/{id}/again", "manager", func(c *ctx) error {
		if _, err := a.Record("deliveries", c.WSID(), c.ID("id")); err != nil {
			return err
		}
		n, err := db.Changed("UPDATE deliveries SET status='waiting',tries=0,next_at=0 WHERE id=? AND (status='failed' OR status='waiting')", c.ID("id"))
		if err != nil {
			return err
		}
		if n == 0 {
			return platform.UserError("This one has arrived or is on its way.")
		}
		nudge(s.post)
		return c.Go("/app/outlets", "Sent again, with the same key.")
	})

	// what other programs can do
	a.API("GET /api/v1/approved", "viewer", func(c *ctx) error {
		since := Row{"n": c.F("since")}.I("n")
		rs, err := db.All(approvedSelect+" AND h.id>? ORDER BY h.id LIMIT 50", c.WSID(), c.UID(), since)
		if err != nil {
			return err
		}
		out := []Row{}
		for _, r := range rs {
			x, err := approvedRow(r)
			if err != nil {
				return err
			}
			out, since = append(out, x), r.I("hid")
		}
		return c.JSON(200, Row{"data": out, "next": since})
	})
	a.API("GET /api/v1/approved/{id}", "viewer", func(c *ctx) error {
		r, err := db.One(approvedSelect+" AND p.id=?", c.WSID(), c.UID(), c.ID("id"))
		if err != nil {
			return err
		}
		if r == nil {
			return platform.ErrNotFound
		}
		x, err := approvedRow(r)
		if err != nil {
			return err
		}
		return c.JSON(200, x)
	})
	a.API("GET /api/v1/pieces", "viewer", func(c *ctx) error {
		rs, err := db.All("SELECT id,title,status,lang AS language,out_on AS planned_for,live_id>0 AS has_approved_text,created_at,updated_at FROM pieces WHERE workspace_id=? AND (private=0 OR user_id=?) AND id>? ORDER BY id LIMIT 100", c.WSID(), c.UID(), Row{"n": c.F("after")}.I("n"))
		if err != nil {
			return err
		}
		return c.JSON(200, Row{"data": rs})
	})
	a.API("GET /api/v1/pieces/{id}", "viewer", func(c *ctx) error {
		p, err := piece(db, c.WSID(), c.UID(), c.ID("id"))
		if err != nil {
			return err
		}
		d, err := document(db, p)
		if err != nil {
			return err
		}
		h, err := s.house(db, c.WSID())
		if err != nil {
			return err
		}
		d.Parts = needed(d)
		text, vs := h.allFindings(d)
		return c.JSON(200, Row{"id": p.I("id"), "status": p.S("status"), "rev": p.I("rev"), "piece": d, "findings": text, "channel_findings": vs})
	})
	a.API("POST /api/v1/pieces", "editor", func(c *ctx) error {
		var in struct {
			Title, Reader, Goal, Avoid, Message, Language string
			PlannedFor                                    string `json:"planned_for"`
			Facts                                         []Fact
			Blocks                                        []Block
		}
		if json.NewDecoder(c.R.Body).Decode(&in) != nil {
			return platform.UserError("Send a JSON object as described in the documentation.")
		}
		f := map[string]string{"title": in.Title, "reader": in.Reader, "goal": in.Goal, "avoid": in.Avoid, "message": in.Message, "lang": in.Language, "out_on": in.PlannedFor}
		b, err := brief(func(k string) string { return f[k] })
		if err != nil {
			return err
		}
		facts, blocks := []Row{}, []Block{}
		for _, x := range in.Facts {
			r, err := factOf(x.Text, x.Source)
			if err != nil {
				return err
			}
			facts = append(facts, r)
		}
		for _, x := range in.Blocks {
			x.Text, x.About = tidy(x.Text), platform.Trunc(200, oneLine(x.About))
			if x.Kind == "" {
				x.Kind = "text"
			}
			if !kind(x.Kind) || len([]rune(x.Text)) > mostText {
				return platform.UserError("A block has a kind (heading, text, list, quote or ask) and up to 20,000 characters.")
			}
			if wantsFakes(x.About) {
				return noFakes
			}
			blocks = append(blocks, x)
		}
		if len(blocks) == 0 {
			blocks = []Block{{Kind: "text", About: "Opening"}, {Kind: "ask", About: "What the reader should do"}}
		}
		if err := a.Spend(c.WSID(), "pieces", 1); err != nil {
			return err
		}
		id, err := s.create(c.WSID(), c.UID(), b, blocks, facts, false)
		if err != nil {
			a.Meter(c.WSID(), "pieces", -1)
			return err
		}
		return c.JSON(201, Row{"id": id, "href": fmt.Sprintf("%s/app/pieces/%d", a.Cfg.BaseURL, id)})
	})
	// checks a text from anywhere, without storing it
	a.API("POST /api/v1/check", "viewer", func(c *ctx) error {
		var in struct {
			Text, Title, Channel, Language, Avoid string
			Facts                                 []Fact
		}
		if json.NewDecoder(c.R.Body).Decode(&in) != nil {
			return platform.UserError("Send a JSON object with a text.")
		}
		text := tidy(in.Text)
		if text == "" || len([]rune(text)) > mostText {
			return platform.UserError("Send a text of up to 20,000 characters.")
		}
		h, err := s.house(db, c.WSID())
		if err != nil {
			return err
		}
		d := &Doc{Facts: in.Facts, Lang: in.Language, Avoid: tidy(in.Avoid), Blocks: []Block{{Kind: "text", Text: text}}}
		if d.Parts, err = partsOf(db, c.WSID()); err != nil {
			return err
		}
		fs, out := h.checkText(d), Row{"characters": Characters(text), "words": Words(text)}
		if in.Channel != "" {
			if _, ok := channel(in.Channel); !ok {
				return platform.UserError("Channels are email, blog, short, product, press and reply.")
			}
			fs = h.checkVersion(d, Version{Channel: in.Channel, Title: oneLine(in.Title), Body: text})
		}
		out["findings"], out["musts"] = fs, musts(fs)
		if fs == nil {
			out["findings"] = []Finding{}
		}
		return c.JSON(200, out)
	})
}
