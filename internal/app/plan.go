package app

import (
	"slices"
	"strconv"
	"time"

	"github.com/imranbru99/monica-ai-alternative-source-code/internal/platform"
)

// Duties a person can have for a piece.
var Duties = []string{"Write", "Review", "Approve", "Collect facts", "Publish by hand", "Other"}

// niceDay writes a day for people.
func niceDay(s string) string {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		return ""
	}
	if d.Year() == time.Now().UTC().Year() || d.Sub(time.Now()).Abs() < 120*24*time.Hour {
		return d.Format("Mon 2 Jan")
	}
	return d.Format("2 Jan 2006")
}

func today() string { return time.Now().UTC().Format("2006-01-02") }

const taskSelect = "SELECT t.*,COALESCE(u.name,'Former member') AS who,p.title AS piece FROM tasks t LEFT JOIN users u ON u.id=t.user_id LEFT JOIN pieces p ON p.id=t.piece_id WHERE t.workspace_id=?1 AND (p.id IS NULL OR p.private=0 OR p.user_id=?2)"

func (s *service) planRoutes() {
	a, db := s.a, s.a.DB
	a.Member("GET /app/plan", "viewer", func(c *ctx) error {
		start, err := time.Parse("2006-01-02", c.F("week"))
		if err != nil {
			start = time.Now().UTC()
		}
		start = start.AddDate(0, 0, -(int(start.Weekday())+6)%7)
		type col struct {
			Day, Name string
			Today     bool
			Out       []Row
		}
		days := []col{}
		for i := range 7 {
			d := start.AddDate(0, 0, i)
			days = append(days, col{Day: d.Format("2006-01-02"), Name: d.Format("Mon 2 Jan"), Today: d.Format("2006-01-02") == today()})
		}
		out, err := db.All("SELECT id,title,status,out_on FROM pieces WHERE workspace_id=? AND (private=0 OR user_id=?) AND out_on BETWEEN ? AND ? ORDER BY title", c.WSID(), c.UID(), days[0].Day, days[6].Day)
		if err != nil {
			return err
		}
		for i := range days {
			for _, o := range out {
				if o.S("out_on") == days[i].Day {
					days[i].Out = append(days[i].Out, o)
				}
			}
		}
		ts, err := db.All(taskSelect+" AND t.due BETWEEN ?3 AND ?4 ORDER BY t.done,t.id", c.WSID(), c.UID(), days[0].Day, days[6].Day)
		if err != nil {
			return err
		}
		late, err := db.All(taskSelect+" AND t.done=0 AND t.due<?3 ORDER BY t.due,t.id LIMIT 100", c.WSID(), c.UID(), min(today(), days[0].Day))
		if err != nil {
			return err
		}
		for _, t := range late {
			t["Day"] = niceDay(t.S("due"))
		}
		ms, err := s.members(c.WSID())
		if err != nil {
			return err
		}
		type row struct {
			Who  string
			Days [][]Row
			N    int
		}
		rows := []row{}
		people := slices.Clone(ms)
		for _, t := range ts { // somebody who left still has tasks here
			if !slices.ContainsFunc(people, func(m Row) bool { return m.I("id") == t.I("user_id") }) {
				people = append(people, Row{"id": t.I("user_id"), "name": t.S("who")})
			}
		}
		for _, m := range people {
			r := row{Who: m.S("name"), Days: make([][]Row, 7)}
			for _, t := range ts {
				if t.I("user_id") == m.I("id") {
					i := slices.IndexFunc(days, func(d col) bool { return d.Day == t.S("due") })
					t["Late"] = !t.B("done") && t.S("due") < today()
					r.Days[i] = append(r.Days[i], t)
					r.N++
				}
			}
			rows = append(rows, r)
		}
		ps, err := db.All("SELECT id,title FROM pieces WHERE workspace_id=? AND (private=0 OR user_id=?) ORDER BY updated_at DESC LIMIT 200", c.WSID(), c.UID())
		if err != nil {
			return err
		}
		_, week := start.ISOWeek()
		return c.Render("plan", Row{"Title": "Plan", "Days": days, "Rows": rows, "Late": late, "Members": ms, "Pieces": ps, "Duties": Duties, "Week": week, "From": days[0].Name, "Until": days[6].Name, "PrevWeek": start.AddDate(0, 0, -7).Format("2006-01-02"), "NextWeek": start.AddDate(0, 0, 7).Format("2006-01-02"), "Default": max(today(), days[0].Day), "Pick": Row{"n": c.F("piece")}.I("n"), "Write": c.Can("editor")})
	})
	a.Member("POST /app/plan", "editor", func(c *ctx) error {
		due, err := day(c.F("due"))
		if err != nil {
			return err
		}
		what, who, pid := c.F("what"), Row{"n": c.F("user")}.I("n"), Row{"n": c.F("piece")}.I("n")
		if due == "" || !slices.Contains(Duties, what) {
			return platform.UserError("Choose what has to be done and until when.")
		}
		if db.Int("SELECT COUNT(*) FROM members WHERE workspace_id=? AND user_id=?", c.WSID(), who) == 0 {
			return platform.UserError("Choose a person of this workspace.")
		}
		t := Row{"workspace_id": c.WSID(), "user_id": who, "what": what, "note": platform.Trunc(300, oneLine(c.F("note"))), "due": due, "by_user": c.UID(), "created_at": platform.Now()}
		title := what
		if pid > 0 {
			p, err := piece(db, c.WSID(), c.UID(), pid)
			if err != nil {
				return err
			}
			if p.B("private") && who != c.UID() {
				return platform.UserError("Only you can open this piece, so nobody else can have a task for it.")
			}
			t["piece_id"], title = pid, what+": "+p.S("title")
		}
		if _, err := db.Insert("tasks", t); err != nil {
			return err
		}
		if who != c.UID() {
			a.Notify(who, "New task until "+niceDay(due)+". "+title, "/app/plan?week="+due)
		}
		return c.Go("/app/plan?week="+due, "Task added.")
	})
	mine := func(c *ctx) (Row, error) {
		t, err := db.One(taskSelect+" AND t.id=?3", c.WSID(), c.UID(), c.ID("id"))
		if err == nil && t == nil {
			err = platform.ErrNotFound
		}
		return t, err
	}
	a.Member("POST /app/plan/{id}/done", "viewer", func(c *ctx) error {
		t, err := mine(c)
		if err != nil {
			return err
		}
		if t.I("user_id") != c.UID() && !c.Can("editor") {
			return platform.ErrForbidden
		}
		if _, err := db.Run("UPDATE tasks SET done=1-done WHERE id=?", t.I("id")); err != nil {
			return err
		}
		if !t.B("done") && t.I("by_user") != c.UID() {
			a.Notify(t.I("by_user"), c.User.S("name")+" finished: "+t.S("what")+" "+t.S("piece"), "/app/plan?week="+t.S("due"))
		}
		return c.Go("/app/plan?week="+t.S("due"), "")
	})
	a.Member("POST /app/plan/{id}/delete", "editor", func(c *ctx) error {
		t, err := mine(c)
		if err != nil {
			return err
		}
		if _, err := db.Run("DELETE FROM tasks WHERE id=?", t.I("id")); err != nil {
			return err
		}
		return c.Go("/app/plan?week="+t.S("due"), "Task removed.")
	})
	a.Member("GET /app/house", "viewer", func(c *ctx) error {
		h, err := s.house(db, c.WSID())
		if err != nil {
			return err
		}
		cs := []Channel{}
		for _, x := range Channels {
			cs = append(cs, h.channel(x.Key))
		}
		return c.Render("house", Row{"Title": "Lengths and names", "Channels": cs, "Known": h.Known, "Alone": alone(db, c.WSID()), "Write": c.Can("manager"), "Rules": len(h.Rules)})
	})
	a.Member("POST /app/house/names", "manager", func(c *ctx) error {
		known := tidy(c.F("known"))
		if len([]rune(known)) > 8000 {
			return platform.UserError("This list is longer than 8,000 characters.")
		}
		if _, err := db.Run("INSERT INTO house(workspace_id,known) VALUES(?,?) ON CONFLICT(workspace_id) DO UPDATE SET known=excluded.known", c.WSID(), known); err != nil {
			return err
		}
		return c.Go("/app/house", "Names saved.")
	})
	a.Member("POST /app/house/alone", "owner", func(c *ctx) error {
		on := c.F("alone") == "1"
		if _, err := db.Run("INSERT INTO house(workspace_id,alone) VALUES(?,?) ON CONFLICT(workspace_id) DO UPDATE SET alone=excluded.alone", c.WSID(), on); err != nil {
			return err
		}
		c.Audit("house.alone", strconv.FormatBool(on))
		return c.Go("/app/house", "Saved.")
	})
	a.Member("POST /app/house/lengths", "manager", func(c *ctx) error {
		ch, ok := channel(c.F("channel"))
		if !ok {
			return platform.ErrNotFound
		}
		n := Row{"t": c.F("title_max"), "l": c.F("least"), "m": c.F("most")}
		if ch.TitleMax == 0 {
			n["t"] = 0
		} else if n.I("t") < 10 || n.I("t") > 200 {
			return platform.UserError("A title can have 10 to 200 characters.")
		}
		if n.I("m") < 10 || n.I("m") > 5000 || n.I("l") < 0 || n.I("l") >= n.I("m") {
			return platform.UserError("The most is between 10 and 5,000, and the least is smaller than the most.")
		}
		if _, err := db.Run("INSERT OR REPLACE INTO lengths(workspace_id,channel,title_max,least,most) VALUES(?,?,?,?,?)", c.WSID(), ch.Key, n.I("t"), n.I("l"), n.I("m")); err != nil {
			return err
		}
		return c.Go("/app/house", ch.Name+": lengths saved.")
	})
}

func (s *service) members(ws int64) ([]Row, error) {
	return s.a.DB.All("SELECT u.id,u.name,m.role FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? ORDER BY u.name", ws)
}

// desk is the first page: what waits for this person, and where every piece stands.
func (s *service) desk(c *ctx) (string, Row, error) {
	db := s.a.DB
	see := " p.workspace_id=?1 AND (p.private=0 OR p.user_id=?2)"
	ts, err := db.All(taskSelect+" AND t.user_id=?2 AND t.done=0 ORDER BY t.due,t.id LIMIT 12", c.WSID(), c.UID())
	if err != nil {
		return "", nil, err
	}
	for _, t := range ts {
		t["Late"], t["Day"] = t.S("due") < today(), niceDay(t.S("due"))
	}
	wait := []Row{}
	if c.Can("manager") {
		rs, err := db.All("SELECT p.*,COALESCE(u.name,'') AS owner FROM pieces p LEFT JOIN users u ON u.id=p.user_id WHERE"+see+" AND p.status='review' ORDER BY p.updated_at", c.WSID(), c.UID())
		if err != nil {
			return "", nil, err
		}
		for _, p := range rs {
			if ok, _ := mayApprove(db, p, c.UID()); ok {
				wait = append(wait, p)
			}
		}
	}
	mine, err := db.All("SELECT p.id,p.title,p.returned,(SELECT COUNT(*) FROM suggestions g WHERE g.piece_id=p.id AND g.status='open') AS sug,(SELECT COUNT(*) FROM remarks r WHERE r.piece_id=p.id AND r.done=0 AND r.user_id!=?2) AS rem FROM pieces p WHERE"+see+" AND p.user_id=?2 AND p.status!='approved' ORDER BY p.updated_at DESC", c.WSID(), c.UID())
	if err != nil {
		return "", nil, err
	}
	mine = slices.DeleteFunc(mine, func(r Row) bool { return r.S("returned") == "" && r.I("sug")+r.I("rem") == 0 })
	all, err := db.All("SELECT p.id,p.title,p.status,p.private,p.out_on,p.updated_at,COALESCE(u.name,'') AS owner,(SELECT COUNT(*) FROM blocks b WHERE b.piece_id=p.id) AS n,(SELECT COUNT(*) FROM blocks b WHERE b.piece_id=p.id AND b.text!='') AS full FROM pieces p LEFT JOIN users u ON u.id=p.user_id WHERE"+see+" ORDER BY p.updated_at DESC,p.id DESC LIMIT 60", c.WSID(), c.UID())
	if err != nil {
		return "", nil, err
	}
	type lane struct {
		Key, Name, Empty string
		Rows             []Row
	}
	lanes := []lane{{"brief", "Brief", "No piece waits for its first words.", nil}, {"draft", "Draft", "Nothing is being written.", nil}, {"review", "In review", "Nobody has asked for approval.", nil}, {"approved", "Approved", "Nothing is approved yet.", nil}}
	for _, p := range all {
		p["Out"] = niceDay(p.S("out_on"))
		k := p.S("status")
		if k == "draft" && p.I("full") == 0 {
			k = "brief"
		}
		for i := range lanes {
			if lanes[i].Key == k && len(lanes[i].Rows) < 8 {
				lanes[i].Rows = append(lanes[i].Rows, p)
			}
		}
	}
	return "desk", Row{"Title": "Desk", "Tasks": ts, "Wait": wait, "MineOpen": mine, "Lanes": lanes, "Write": c.Can("editor"), "Any": len(all) > 0}, nil
}

// remind tells everybody once about a task on its last day.
func (s *service) remind() {
	rs, err := s.a.DB.All("SELECT t.id,t.user_id,t.what,t.due,COALESCE(p.title,'') AS piece FROM tasks t JOIN members m ON m.workspace_id=t.workspace_id AND m.user_id=t.user_id LEFT JOIN pieces p ON p.id=t.piece_id WHERE t.done=0 AND t.told=0 AND t.due=?", today())
	if err != nil {
		return
	}
	for _, t := range rs {
		if n, err := s.a.DB.Changed("UPDATE tasks SET told=1 WHERE id=? AND told=0", t.I("id")); err == nil && n == 1 {
			s.a.Notify(t.I("user_id"), "Due today. "+t.S("what")+" "+t.S("piece"), "/app/plan?week="+t.S("due"))
		}
	}
}
