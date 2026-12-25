package app

import (
	"fmt"
	"strings"

	"github.com/imranbru99/monica-ai-alternative-source-code/internal/platform"
)

// mentions reports whether a text uses a part, directly or through other parts.
func mentions(text, key string, parts map[string]string) bool {
	seen := map[string]bool{}
	var walk func(t string) bool
	walk = func(t string) bool {
		for _, m := range partMark.FindAllStringSubmatch(t, -1) {
			k := partKey(m[1])
			if k == key {
				return true
			}
			if !seen[k] {
				seen[k] = true
				if walk(parts[k]) {
					return true
				}
			}
		}
		return false
	}
	return walk(text)
}

// use is a place where a part appears.
type use struct {
	Piece          Row
	Place          string
	Changes        []Change
	Closed, Direct bool
}

func (s *service) uses(db reader, ws int64, key string, parts map[string]string) ([]use, error) {
	rs, err := db.All("SELECT p.*,b.about AS place,b.text AS body FROM blocks b JOIN pieces p ON p.id=b.piece_id WHERE p.workspace_id=?1 AND instr(b.text,'[[')>0 UNION ALL SELECT p.*,v.channel,v.body FROM versions v JOIN pieces p ON p.id=v.piece_id WHERE p.workspace_id=?1 AND instr(v.body,'[[')>0", ws)
	out := []use{}
	for _, r := range rs {
		if mentions(r.S("body"), key, parts) {
			place := r.S("place")
			if c, ok := channel(place); ok {
				place = c.Name
			}
			out = append(out, use{Piece: r, Place: place, Closed: r.S("status") == "approved"})
		}
	}
	return out, err
}

func (s *service) partRoutes() {
	a, db := s.a, s.a.DB
	check := func(name, body string) error {
		switch {
		case name == "" || len([]rune(name)) > 80 || strings.ContainsAny(name, "[]"):
			return platform.UserError("A name has 1 to 80 characters and no square brackets.")
		case body == "" || len([]rune(body)) > 8000:
			return platform.UserError("A part has 1 to 8,000 characters.")
		}
		return nil
	}
	a.Member("GET /app/parts", "viewer", func(c *ctx) error {
		rs, err := db.All("SELECT p.*,COALESCE(u.name,'') AS who FROM parts p LEFT JOIN users u ON u.id=p.user_id WHERE p.workspace_id=? ORDER BY p.name", c.WSID())
		if err != nil {
			return err
		}
		all, err := partsOf(db, c.WSID())
		if err != nil {
			return err
		}
		for _, r := range rs {
			us, err := s.uses(db, c.WSID(), r.S("key"), all)
			if err != nil {
				return err
			}
			r["Uses"], r["Full"] = len(us), fill(r.S("body"), all)
		}
		return c.Render("parts", Row{"Title": "Reusable parts", "Rows": rs, "Write": c.Can("editor")})
	})
	a.Member("POST /app/parts", "editor", func(c *ctx) error {
		name, body := oneLine(c.F("name")), tidy(c.F("body"))
		if err := check(name, body); err != nil {
			return err
		}
		var id int64
		if err := s.tx(func(db store) error {
			if db.Int("SELECT COUNT(*) FROM parts WHERE workspace_id=? AND key=?", c.WSID(), partKey(name)) > 0 {
				return platform.UserError("There already is a part with this name.")
			}
			all, err := partsOf(db, c.WSID())
			if err != nil {
				return err
			}
			if mentions(body, partKey(name), all) {
				return platform.UserError("This part would contain itself.")
			}
			id, err = db.Insert("parts", Row{"workspace_id": c.WSID(), "name": name, "key": partKey(name), "body": body, "user_id": c.UID(), "updated_at": platform.Now()})
			if err != nil {
				return err
			}
			all[partKey(name)] = body
			return s.ripple(db, c.WSID(), c.UID(), name, all) // texts may have mentioned it before it existed
		}); err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/parts/%d", id), "Part added. Write [["+name+"]] where it should appear.")
	})
	page := func(c *ctx, r Row, typed string) error {
		all, err := partsOf(db, c.WSID())
		if err != nil {
			return err
		}
		us, err := s.uses(db, c.WSID(), r.S("key"), all)
		if err != nil {
			return err
		}
		next := map[string]string{}
		for k, v := range all {
			next[k] = v
		}
		next[r.S("key")] = typed
		hidden, shown := 0, []use{}
		for _, u := range us {
			if u.Piece.B("private") && u.Piece.I("user_id") != c.UID() {
				hidden++
				continue
			}
			if typed != "" {
				u.Changes = compare(fill(u.Piece.S("body"), all), fill(u.Piece.S("body"), next))
			}
			shown = append(shown, u)
		}
		inside, err := db.All("SELECT id,name,body FROM parts WHERE workspace_id=? AND id!=? ORDER BY name", c.WSID(), r.I("id"))
		if err != nil {
			return err
		}
		in := []Row{}
		for _, p := range inside {
			if mentions(p.S("body"), r.S("key"), all) {
				in = append(in, p)
			}
		}
		return c.Render("part", Row{"Title": r.S("name"), "R": r, "Uses": shown, "Hidden": hidden, "In": in, "Typed": typed, "Full": fill(r.S("body"), all), "Write": c.Can("editor")})
	}
	a.Member("GET /app/parts/{id}", "viewer", func(c *ctx) error {
		r, err := a.Record("parts", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		return page(c, r, "")
	})
	a.Member("POST /app/parts/{id}", "editor", func(c *ctx) error {
		r, err := a.Record("parts", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		body := tidy(c.F("body"))
		if err := check(r.S("name"), body); err != nil {
			return err
		}
		all, err := partsOf(db, c.WSID())
		if err != nil {
			return err
		}
		if mentions(body, r.S("key"), all) {
			return platform.UserError("This part would contain itself.")
		}
		if c.F("rev") != r.S("rev") {
			return platform.UserError("Somebody changed this part in the meantime. Look at it again.")
		}
		if c.F("confirm") != "1" { // first show where the change will appear
			return page(c, r, body)
		}
		if err := s.tx(func(db store) error {
			all, err := partsOf(db, c.WSID())
			if err != nil {
				return err
			}
			if mentions(body, r.S("key"), all) {
				return platform.UserError("This part would contain itself.")
			}
			n, err := db.Changed("UPDATE parts SET body=?,rev=rev+1,user_id=?,updated_at=? WHERE id=? AND workspace_id=? AND rev=?", body, c.UID(), platform.Now(), r.I("id"), c.WSID(), c.F("rev"))
			if err != nil {
				return err
			}
			if n == 0 {
				return platform.UserError("Somebody changed this part in the meantime. Look at it again.")
			}
			all[r.S("key")] = body
			return s.ripple(db, c.WSID(), c.UID(), r.S("name"), all)
		}); err != nil {
			return err
		}
		c.Audit("part.change", r.S("name"))
		return c.Go("/app/parts/"+r.S("id"), "Part changed everywhere it is used. Approved texts keep their wording.")
	})
	a.Member("POST /app/parts/{id}/delete", "editor", func(c *ctx) error {
		r, err := a.Record("parts", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		if err := s.tx(func(db store) error {
			all, err := partsOf(db, c.WSID())
			if err != nil {
				return err
			}
			us, err := s.uses(db, c.WSID(), r.S("key"), all)
			if err != nil {
				return err
			}
			n := 0
			for k, b := range all {
				if k != r.S("key") && mentions(b, r.S("key"), all) {
					n++
				}
			}
			if len(us)+n > 0 {
				return platform.UserError(fmt.Sprintf("This part is still used in %d places. Take it out there first.", len(us)+n))
			}
			return gone(db.Changed("DELETE FROM parts WHERE id=? AND workspace_id=?", r.I("id"), c.WSID()))
		}); err != nil {
			return err
		}
		return c.Go("/app/parts", "Part deleted.")
	})
	a.API("GET /api/v1/parts", "viewer", func(c *ctx) error {
		rs, err := db.All("SELECT id,name,body,updated_at FROM parts WHERE workspace_id=? ORDER BY name", c.WSID())
		if err != nil {
			return err
		}
		all, err := partsOf(db, c.WSID())
		if err != nil {
			return err
		}
		for _, r := range rs {
			r["text"] = fill(r.S("body"), all)
		}
		return c.JSON(200, Row{"data": rs})
	})
}

// ripple notes a changed part in every open piece that uses it. The text of these pieces is another one now, so a
// person who is reading for approval has to read again.
func (s *service) ripple(db store, ws, uid int64, name string, parts map[string]string) error {
	us, err := s.uses(db, ws, partKey(name), parts)
	if err != nil {
		return err
	}
	done := map[int64]bool{}
	for _, u := range us {
		id := u.Piece.I("id")
		if u.Closed || done[id] {
			continue
		}
		done[id] = true
		if err := db.Run("UPDATE pieces SET rev=rev+1,updated_at=? WHERE id=?", platform.Now(), id); err != nil {
			return err
		}
		if err := db.Run("INSERT OR IGNORE INTO hands(piece_id,user_id) VALUES(?,?)", id, uid); err != nil {
			return err
		}
		if _, err := record(db, u.Piece, uid, "Reusable part changed: "+name, false, ""); err != nil {
			return err
		}
	}
	return nil
}
