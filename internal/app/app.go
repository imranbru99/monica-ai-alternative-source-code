package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/imranbru99/monica-ai-alternative-source-code/internal/agent"
	"github.com/imranbru99/monica-ai-alternative-source-code/internal/platform"
)

type (
	// Row is a database record.
	Row = platform.Row
	ctx = platform.Ctx
)

const schema = `
CREATE TABLE IF NOT EXISTS pieces(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, title TEXT NOT NULL, reader TEXT NOT NULL DEFAULT '', goal TEXT NOT NULL DEFAULT '', avoid TEXT NOT NULL DEFAULT '', message TEXT NOT NULL DEFAULT '', lang TEXT NOT NULL DEFAULT 'English', out_on TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'draft', private INTEGER NOT NULL DEFAULT 0, rev INTEGER NOT NULL DEFAULT 1, asked_by INTEGER NOT NULL DEFAULT 0, returned TEXT NOT NULL DEFAULT '', live_id INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_pieces ON pieces(workspace_id,updated_at);
CREATE TABLE IF NOT EXISTS facts(id INTEGER PRIMARY KEY AUTOINCREMENT, piece_id INTEGER NOT NULL REFERENCES pieces(id) ON DELETE CASCADE, text TEXT NOT NULL, source TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS ix_facts ON facts(piece_id);
CREATE TABLE IF NOT EXISTS blocks(id INTEGER PRIMARY KEY AUTOINCREMENT, piece_id INTEGER NOT NULL REFERENCES pieces(id) ON DELETE CASCADE, pos INTEGER NOT NULL, kind TEXT NOT NULL DEFAULT 'text', about TEXT NOT NULL DEFAULT '', text TEXT NOT NULL DEFAULT '', by_person INTEGER NOT NULL DEFAULT 0, rev INTEGER NOT NULL DEFAULT 1, user_id INTEGER NOT NULL DEFAULT 0, updated_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_blocks ON blocks(piece_id,pos);
CREATE TABLE IF NOT EXISTS versions(id INTEGER PRIMARY KEY AUTOINCREMENT, piece_id INTEGER NOT NULL REFERENCES pieces(id) ON DELETE CASCADE, channel TEXT NOT NULL, title TEXT NOT NULL DEFAULT '', body TEXT NOT NULL DEFAULT '', origin TEXT NOT NULL DEFAULT 'rules', basis TEXT NOT NULL DEFAULT '', by_person INTEGER NOT NULL DEFAULT 0, rev INTEGER NOT NULL DEFAULT 1, left_out TEXT NOT NULL DEFAULT '', offer TEXT NOT NULL DEFAULT '', UNIQUE(piece_id,channel));
CREATE TABLE IF NOT EXISTS history(id INTEGER PRIMARY KEY AUTOINCREMENT, piece_id INTEGER NOT NULL REFERENCES pieces(id) ON DELETE CASCADE, n INTEGER NOT NULL, user_id INTEGER NOT NULL, what TEXT NOT NULL, doc TEXT NOT NULL, approved INTEGER NOT NULL DEFAULT 0, note TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_history ON history(piece_id,n);
CREATE TABLE IF NOT EXISTS hands(piece_id INTEGER NOT NULL REFERENCES pieces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, PRIMARY KEY(piece_id,user_id));
CREATE TABLE IF NOT EXISTS remarks(id INTEGER PRIMARY KEY AUTOINCREMENT, piece_id INTEGER NOT NULL REFERENCES pieces(id) ON DELETE CASCADE, block_id INTEGER NOT NULL DEFAULT 0, user_id INTEGER NOT NULL, body TEXT NOT NULL, done INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_remarks ON remarks(piece_id);
CREATE TABLE IF NOT EXISTS suggestions(id INTEGER PRIMARY KEY AUTOINCREMENT, piece_id INTEGER NOT NULL REFERENCES pieces(id) ON DELETE CASCADE, block_id INTEGER NOT NULL, user_id INTEGER NOT NULL, origin TEXT NOT NULL DEFAULT 'person', pos INTEGER NOT NULL DEFAULT 0, pre TEXT NOT NULL DEFAULT '', before TEXT NOT NULL DEFAULT '', after TEXT NOT NULL DEFAULT '', post TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'open', decided_by INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_suggestions ON suggestions(piece_id,status);
CREATE TABLE IF NOT EXISTS parts(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, name TEXT NOT NULL, key TEXT NOT NULL, body TEXT NOT NULL, rev INTEGER NOT NULL DEFAULT 1, user_id INTEGER NOT NULL, updated_at INTEGER NOT NULL, UNIQUE(workspace_id,key));
CREATE TABLE IF NOT EXISTS jobs(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, piece_id INTEGER NOT NULL REFERENCES pieces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, kind TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'running', error TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_jobs ON jobs(status);
CREATE INDEX IF NOT EXISTS ix_jobs_piece ON jobs(piece_id);
CREATE TABLE IF NOT EXISTS steps(id INTEGER PRIMARY KEY AUTOINCREMENT, job_id INTEGER NOT NULL REFERENCES jobs(id) ON DELETE CASCADE, block_id INTEGER NOT NULL DEFAULT 0, channel TEXT NOT NULL DEFAULT '', wish TEXT NOT NULL DEFAULT '', base_rev INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL DEFAULT 'waiting', paid INTEGER NOT NULL DEFAULT 0, answer TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS ix_steps ON steps(job_id);
CREATE TABLE IF NOT EXISTS tasks(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, piece_id INTEGER REFERENCES pieces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, what TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', due TEXT NOT NULL, done INTEGER NOT NULL DEFAULT 0, told INTEGER NOT NULL DEFAULT 0, by_user INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_tasks ON tasks(workspace_id,due);
CREATE TABLE IF NOT EXISTS links(id INTEGER PRIMARY KEY AUTOINCREMENT, piece_id INTEGER NOT NULL REFERENCES pieces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, hash TEXT NOT NULL UNIQUE, tail TEXT NOT NULL, until INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS outlets(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, name TEXT NOT NULL, address TEXT NOT NULL, secret TEXT NOT NULL, active INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS deliveries(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, outlet_id INTEGER NOT NULL REFERENCES outlets(id) ON DELETE CASCADE, piece_id INTEGER REFERENCES pieces(id) ON DELETE CASCADE, event TEXT NOT NULL, snap INTEGER NOT NULL DEFAULT 0, key TEXT NOT NULL UNIQUE, body TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'waiting', tries INTEGER NOT NULL DEFAULT 0, next_at INTEGER NOT NULL DEFAULT 0, note TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_deliveries ON deliveries(status,next_at);
CREATE UNIQUE INDEX IF NOT EXISTS ux_deliveries ON deliveries(outlet_id,event,snap) WHERE snap>0;
CREATE TABLE IF NOT EXISTS lengths(workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, channel TEXT NOT NULL, title_max INTEGER NOT NULL, least INTEGER NOT NULL, most INTEGER NOT NULL, PRIMARY KEY(workspace_id,channel));
CREATE TABLE IF NOT EXISTS house(workspace_id INTEGER PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE, known TEXT NOT NULL DEFAULT '', alone INTEGER NOT NULL DEFAULT 0);
`

type service struct {
	a          *platform.App
	bg         context.Context
	wake, post chan struct{}
	busy       sync.Map
	pause      func(int) time.Duration
}

func newService(bg context.Context, a *platform.App) *service {
	return &service{a: a, bg: bg, wake: make(chan struct{}, 1), post: make(chan struct{}, 1), pause: func(n int) time.Duration { return time.Duration(1+3*n) * time.Second }}
}

func nudge(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// reader is a database or a transaction.
type reader interface {
	All(q string, args ...any) ([]Row, error)
	One(q string, args ...any) (Row, error)
	Int(q string, args ...any) int64
}

// store offers the same helpers inside a transaction.
type store struct{ tx *sql.Tx }

func (s store) All(q string, args ...any) ([]Row, error) {
	rows, err := s.tx.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []Row{}
	for rows.Next() {
		vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		r := Row{}
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				r[c] = string(b)
			} else {
				r[c] = vals[i]
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s store) One(q string, args ...any) (Row, error) {
	rs, err := s.All(q, args...)
	if err != nil || len(rs) == 0 {
		return nil, err
	}
	return rs[0], nil
}

func (s store) Int(q string, args ...any) int64 {
	var n sql.NullInt64
	if s.tx.QueryRow(q, args...).Scan(&n) != nil {
		return 0
	}
	return n.Int64
}

func (s store) Run(q string, args ...any) error { _, err := s.tx.Exec(q, args...); return err }

func (s store) Changed(q string, args ...any) (int64, error) {
	r, err := s.tx.Exec(q, args...)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

func (s store) Insert(table string, r Row) (int64, error) {
	cols, marks, args := []string{}, []string{}, []any{}
	for k, v := range r {
		cols, marks, args = append(cols, k), append(marks, "?"), append(args, v)
	}
	res, err := s.tx.Exec("INSERT INTO "+table+"("+strings.Join(cols, ",")+") VALUES("+strings.Join(marks, ",")+")", args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// tx runs fn in a transaction. fn must only use the store it is given: asking the pool for a second connection could wait forever.
func (s *service) tx(fn func(store) error) error {
	t, err := s.a.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = t.Rollback() }()
	if err := fn(store{t}); err != nil {
		return err
	}
	return t.Commit()
}

// piece loads a piece that this person may open. A private piece exists only for its author.
func piece(db reader, ws, uid, id int64) (Row, error) {
	p, err := db.One("SELECT * FROM pieces WHERE id=? AND workspace_id=? AND (private=0 OR user_id=?)", id, ws, uid)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, platform.ErrNotFound
	}
	return p, nil
}

// document reads the whole piece as it is now.
func document(db reader, p Row) (*Doc, error) {
	d := &Doc{Title: p.S("title"), Reader: p.S("reader"), Goal: p.S("goal"), Avoid: p.S("avoid"), Message: p.S("message"), Lang: p.S("lang"), OutOn: p.S("out_on"), Facts: []Fact{}, Blocks: []Block{}, Versions: []Version{}}
	fs, err := db.All("SELECT * FROM facts WHERE piece_id=? ORDER BY id", p.I("id"))
	if err != nil {
		return nil, err
	}
	for _, f := range fs {
		d.Facts = append(d.Facts, Fact{f.I("id"), f.S("text"), f.S("source")})
	}
	bs, err := db.All("SELECT * FROM blocks WHERE piece_id=? ORDER BY pos,id", p.I("id"))
	if err != nil {
		return nil, err
	}
	for _, b := range bs {
		d.Blocks = append(d.Blocks, Block{b.I("id"), b.S("kind"), b.S("about"), b.S("text"), b.B("by_person"), b.I("rev")})
	}
	vs, err := db.All("SELECT * FROM versions WHERE piece_id=?", p.I("id"))
	if err != nil {
		return nil, err
	}
	for _, c := range Channels {
		for _, v := range vs {
			if v.S("channel") == c.Key {
				d.Versions = append(d.Versions, Version{c.Key, v.S("title"), v.S("body"), v.S("origin"), v.S("basis"), v.B("by_person"), v.I("rev")})
			}
		}
	}
	d.Parts, err = partsOf(db, p.I("workspace_id"))
	return d, err
}

func partsOf(db reader, ws int64) (map[string]string, error) {
	rs, err := db.All("SELECT key,body FROM parts WHERE workspace_id=?", ws)
	m := map[string]string{}
	for _, r := range rs {
		m[r.S("key")] = r.S("body")
	}
	return m, err
}

// needed keeps only the parts a piece uses, for its history.
func needed(d *Doc) map[string]string {
	out := map[string]string{}
	var walk func(t string)
	walk = func(t string) {
		for _, m := range partMark.FindAllStringSubmatch(t, -1) {
			k := partKey(m[1])
			if b, ok := d.Parts[k]; ok {
				if _, seen := out[k]; !seen {
					out[k] = b
					walk(b)
				}
			}
		}
	}
	for _, b := range d.Blocks {
		walk(b.Text)
	}
	for _, v := range d.Versions {
		walk(v.Body)
	}
	return out
}

func readDoc(s string) (*Doc, error) {
	d := &Doc{}
	err := json.Unmarshal([]byte(s), d)
	return d, err
}

const keepHistory = 300

// record adds the present state to the history of a piece.
func record(db store, p Row, uid int64, what string, approved bool, note string) (int64, error) {
	d, err := document(db, p)
	if err != nil {
		return 0, err
	}
	d.Parts = needed(d)
	b, err := json.Marshal(d)
	if err != nil {
		return 0, err
	}
	n := db.Int("SELECT COALESCE(MAX(n),0)+1 FROM history WHERE piece_id=?", p.I("id"))
	id, err := db.Insert("history", Row{"piece_id": p.I("id"), "n": n, "user_id": uid, "what": what, "doc": string(b), "approved": approved, "note": note, "created_at": platform.Now()})
	if err != nil {
		return 0, err
	}
	return id, db.Run("DELETE FROM history WHERE piece_id=? AND approved=0 AND n<=?", p.I("id"), n-keepHistory)
}

const locked = platform.UserError("This piece is approved and locked. Open it again first, then change it.")

// change is the only way to alter a piece. It refuses locked pieces, counts the revision, remembers whose hands
// were on it and writes the history, all in one transaction.
func (s *service) change(ws, uid, id int64, what string, fn func(store, Row) error) error {
	return s.changed(ws, uid, id, func() string { return what }, fn)
}

func (s *service) changed(ws, uid, id int64, what func() string, fn func(store, Row) error) error {
	err := s.tx(func(db store) error {
		p, err := piece(db, ws, uid, id)
		if err != nil {
			return err
		}
		if p.S("status") == "approved" {
			return locked
		}
		if err := fn(db, p); err != nil {
			return err
		}
		if err := db.Run("UPDATE pieces SET rev=rev+1,updated_at=? WHERE id=?", platform.Now(), id); err != nil {
			return err
		}
		if err := db.Run("INSERT OR IGNORE INTO hands(piece_id,user_id) VALUES(?,?)", id, uid); err != nil {
			return err
		}
		if p, err = piece(db, ws, uid, id); err != nil {
			return err
		}
		_, err = record(db, p, uid, what(), false, "")
		return err
	})
	if err == nil {
		s.tell(id, uid, what())
	}
	return err
}

// tell lets open pages know that something changed. It never carries text of the piece, and news about a closed
// piece only goes to its author.
func (s *service) tell(id, uid int64, what string) {
	p, _ := s.a.DB.One("SELECT workspace_id,private,user_id FROM pieces WHERE id=?", id)
	if p == nil {
		return
	}
	topic := fmt.Sprintf("ws:%d", p.I("workspace_id"))
	if p.B("private") {
		topic = fmt.Sprintf("user:%d", p.I("user_id"))
	}
	u, _ := s.a.DB.One("SELECT name FROM users WHERE id=?", uid)
	s.a.Hub.Publish(topic, "piece", Row{"id": id, "name": u.S("name"), "what": what})
}

func (s *service) house(db reader, ws int64) (*House, error) {
	h := &House{Sizes: map[string]Channel{}}
	rs, err := db.All("SELECT * FROM stylerules WHERE workspace_id=? AND active=1 ORDER BY id", ws)
	if err != nil {
		return nil, err
	}
	for _, r := range rs {
		h.Rules = append(h.Rules, Rule{Name: r.S("name"), Kind: r.S("kind"), Words: r.S("words"), Instead: r.S("instead"), Why: r.S("why"), Channel: strings.ToLower(r.S("channel")), Most: int(r.I("most")), Must: r.S("weight") == "must"})
	}
	for i := range h.Rules {
		for _, c := range Channels {
			if h.Rules[i].Channel == strings.ToLower(c.Name) {
				h.Rules[i].Channel = c.Key
			}
		}
	}
	w, err := db.One("SELECT known FROM house WHERE workspace_id=?", ws)
	if err != nil {
		return nil, err
	}
	h.Known = w.S("known")
	ls, err := db.All("SELECT * FROM lengths WHERE workspace_id=?", ws)
	for _, l := range ls {
		if c, ok := channel(l.S("channel")); ok {
			c.TitleMax, c.Least, c.Most = int(l.I("title_max")), int(l.I("least")), int(l.I("most"))
			h.Sizes[c.Key] = c
		}
	}
	return h, err
}

func (s *service) model(ws int64) agent.Model {
	t := .4
	w, _ := s.a.DB.One("SELECT * FROM workspaces WHERE id=?", ws)
	if w.S("llm_base") != "" && w.S("llm_model") != "" {
		return agent.Model{Base: w.S("llm_base"), Name: w.S("llm_model"), Key: s.a.Open(w.S("llm_key")), AllowPrivate: s.a.Cfg.AllowPrivateNet, Temperature: &t, MaxTokens: 2000}
	}
	return agent.Model{Base: s.a.Cfg.LLMBase, Name: s.a.Cfg.LLMModel, Key: s.a.Cfg.LLMKey, AllowPrivate: true, Temperature: &t, MaxTokens: 2000}
}

func channelNames() []string {
	out := []string{"every text"}
	for _, c := range Channels {
		out = append(out, strings.ToLower(c.Name))
	}
	return out
}

// Setup adds the product to the platform.
func Setup(bg context.Context, a *platform.App) error {
	s := newService(bg, a)
	if _, err := a.DB.Exec(schema); err != nil {
		return err
	}
	if err := a.AddResource(&platform.Resource{Key: "stylerules", Title: "House style", Singular: "rule", Icon: "book", Write: "manager", Order: "active DESC,kind,id",
		Desc: "Rules that every text is checked against. They work without a language model and point at the exact place.",
		Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "kind", Label: "What it checks", Type: "select", Options: []string{"word", "sentence", "address", "claim", "notice"}, List: true, Help: "Word: words to avoid or replace. Sentence: the longest sentence. Address: forms that do not fit how you speak to readers. Claim: words that need a fact with a source. Notice: text that has to be there."},
			{Name: "words", Label: "Words or notice", Type: "textarea", Help: "Separate words and phrases with commas or lines. For a notice, the complete text."},
			{Name: "instead", Label: "Use this instead", Type: "text", List: true},
			{Name: "most", Label: "Most words in a sentence", Type: "number", Default: "25"},
			{Name: "why", Label: "Why", Type: "text", Required: true, List: true, Help: "Shown to the writer next to the place."},
			{Name: "good", Label: "Good example", Type: "text"},
			{Name: "bad", Label: "Bad example", Type: "text"},
			{Name: "channel", Label: "Where", Type: "select", Options: channelNames(), Help: "Every text, or only the version for one channel."},
			{Name: "weight", Label: "Weight", Type: "select", Options: []string{"should", "must"}, List: true, Help: "A broken “must” can only be approved with a written reason."},
			{Name: "active", Label: "In use", Type: "bool", Default: "1"},
		},
		Check: func(_ *ctx, r Row) error {
			switch k := r.S("kind"); {
			case k == "sentence" && (r.I("most") < 5 || r.I("most") > 100):
				return platform.UserError("The longest sentence can have 5 to 100 words.")
			case k != "sentence" && len(list(r.S("words"))) == 0:
				return platform.UserError("Enter the words or the notice.")
			}
			return nil
		}}); err != nil {
		return err
	}
	if err := a.AddResource(&platform.Resource{Key: "outlines", Title: "Outlines", Singular: "outline", Icon: "layers",
		Desc: "Ready-made orders of blocks to start a piece with.",
		Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "about", Label: "When to use it", Type: "text", List: true},
			{Name: "blocks", Label: "Blocks", Type: "textarea", Required: true, Help: "One block on each line, as kind: purpose. Kinds are heading, text, list, quote and ask. Example: text: What changes and when"},
		},
		Check: func(_ *ctx, r Row) error { _, err := outline(r.S("blocks")); return err }}); err != nil {
		return err
	}
	s.pieceRoutes()
	s.reviewRoutes()
	s.partRoutes()
	s.planRoutes()
	s.outRoutes()
	s.jobRoutes()
	a.Dashboard = s.desk
	a.Starter = s.starter
	s.start(bg)
	return nil
}

func outline(t string) ([]Block, error) {
	out := []Block{}
	for _, l := range items(tidy(t)) {
		k, about, ok := strings.Cut(l, ":")
		k = strings.ToLower(strings.TrimSpace(k))
		if !ok || !kind(k) {
			return nil, platform.UserError("“" + platform.Trunc(60, l) + "” does not start with heading, text, list, quote or ask and a colon.")
		}
		out = append(out, Block{Kind: k, About: platform.Trunc(200, strings.TrimSpace(about))})
	}
	if len(out) == 0 || len(out) > 40 {
		return nil, platform.UserError("An outline has 1 to 40 blocks.")
	}
	return out, nil
}

func kind(k string) bool {
	for _, x := range Kinds {
		if x == k {
			return true
		}
	}
	return false
}

func isUser(err error) bool { return errors.As(err, new(platform.UserError)) }
