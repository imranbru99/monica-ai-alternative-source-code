package app

import (
	"context"
	"time"

	"github.com/imranbru99/monica-ai-alternative-source-code/internal/platform"
)

var firstRules = []Row{
	{"name": "Short sentences", "kind": "sentence", "most": 25, "why": "People read this on a phone.", "good": "The course starts on Tuesday. It has 8 evenings.", "bad": "The course, which starts on Tuesday and which has 8 evenings, is …", "weight": "should"},
	{"name": "Plain words", "kind": "word", "words": "utilise, utilize, leverage", "instead": "use", "why": "A short word does the same work.", "good": "Use the side door.", "bad": "Utilise the side door.", "weight": "should"},
	{"name": "Claims need proof", "kind": "claim", "words": "best, unique, guaranteed, leading, number one, finest", "why": "Say what is true and can be shown.", "good": "Six wheels, one for everybody.", "bad": "The best studio in town.", "weight": "must"},
}

var firstOutlines = []Row{
	{"name": "Announcement", "about": "Something new, or something that changes", "blocks": "heading: The news in one line\ntext: What happens, when and for whom\ntext: What it costs and what is included\nlist: What people get\nask: What the reader should do"},
	{"name": "Reply to a message", "about": "An answer to a question or a complaint", "blocks": "text: Show that you have understood\ntext: What you can do, and by when\nask: What happens next"},
	{"name": "Press note", "about": "For a local paper", "blocks": "heading: Headline\ntext: Who, what, when and where in two sentences\ntext: Why it matters to people nearby\nquote: Somebody who is responsible, in their own words\nask: Who answers questions"},
}

func (s *service) starter(ws, owner int64) error {
	for table, rs := range map[string][]Row{"stylerules": firstRules, "outlines": firstOutlines} {
		for _, r := range rs {
			x := Row{"workspace_id": ws, "created_by": owner, "created_at": platform.Now()}
			for k, v := range r {
				x[k] = v
			}
			if table == "stylerules" {
				x["active"], x["channel"] = 1, "every text"
			}
			if _, err := s.a.DB.Insert(table, x); err != nil {
				return err
			}
		}
	}
	return nil
}

// Seed fills the demo workspace: a small pottery studio with six pieces at different stages.
func Seed(a *platform.App, ws, owner int64) error {
	s, db := newService(context.Background(), a), a.DB
	if err := s.starter(ws, owner); err != nil {
		return err
	}
	who := map[string]int64{"olivia": owner}
	for n, mail := range map[string]string{"mahin": "manager@demo.test", "elena": "editor@demo.test", "victor": "viewer@demo.test"} {
		who[n] = db.Int("SELECT id FROM users WHERE email=?", mail)
	}
	now := platform.Now()
	for _, r := range []Row{
		{"name": "Guests, not customers", "kind": "word", "words": "customers, customer, clients", "instead": "guests", "why": "People who work with clay here are guests.", "weight": "should", "channel": "every text"},
		{"name": "Say you", "kind": "address", "words": "one must, the participant, participants should", "instead": "you", "why": "We speak to the reader directly.", "good": "You bring an apron.", "bad": "Participants should bring an apron.", "weight": "should", "channel": "every text"},
		{"name": "Who writes", "kind": "notice", "words": "Saltmarsh Pottery, 4 Quay Lane, Arden Mill", "why": "Every email says who it comes from.", "weight": "must", "channel": "email"},
	} {
		r["workspace_id"], r["created_by"], r["created_at"], r["active"] = ws, owner, now-40*86400, 1
		if _, err := db.Insert("stylerules", r); err != nil {
			return err
		}
	}
	if _, err := db.Run("UPDATE stylerules SET created_at=? WHERE workspace_id=?", now-40*86400, ws); err != nil {
		return err
	}
	if _, err := db.Insert("posts", Row{"slug": "write-the-facts-first", "title": "Write the facts first", "summary": "Five minutes with a list of facts save an hour of corrections.", "created_at": now - 6*86400, "body": "Most corrections in a business text are not about style. They are about a price that was true last year, or a date that somebody remembered wrongly.\n\nSo begin with a list and write no sentence yet. Put in each number that readers will act on: price, date, opening hours. Put in the exact words of a quotation, and who said them. Note where each fact comes from. “Price list” is enough.\n\nBlotter then compares every number, name and quotation in the text with your list. What is not there is marked. The mark does not say that you are wrong. It says that nobody has shown where this comes from."}); err != nil {
		return err
	}
	if _, err := db.Insert("house", Row{"workspace_id": ws, "known": "Saltmarsh Pottery, Quay Lane, Arden Mill"}); err != nil {
		return err
	}
	for _, p := range [][2]string{
		{"Address", "Saltmarsh Pottery, 4 Quay Lane, Arden Mill"},
		{"Email closing", "Warm regards from the studio\n[[Address]]"},
		{"About us", "Saltmarsh Pottery is a studio with 6 wheels and 1 gas kiln. It opened in 2014 and gives courses for beginners all year. [[Address]]"},
	} {
		if _, err := db.Insert("parts", Row{"workspace_id": ws, "name": p[0], "key": partKey(p[0]), "body": p[1], "user_id": owner, "updated_at": now - 30*86400}); err != nil {
			return err
		}
	}
	t := time.Now().UTC()
	next := func(d time.Weekday, after int) time.Time {
		x := t.AddDate(0, 0, after)
		return x.AddDate(0, 0, (int(d)-int(x.Weekday())+7)%7)
	}
	say, iso := "Monday 2 January", "2006-01-02"
	start, open, prices := next(time.Tuesday, 35), next(time.Saturday, 16), t.AddDate(0, 0, -t.Day()+1).AddDate(0, 1, 0)
	if prices.Sub(t) < 6*24*time.Hour {
		prices = prices.AddDate(0, 1, 0)
	}
	fact := func(text, source string) Row { return Row{"text": text, "source": source} }
	make := func(uid int64, b Row, private bool, facts []Row, blocks ...Block) (int64, error) {
		for _, k := range []string{"reader", "goal", "avoid", "message", "out_on"} {
			if b[k] == nil {
				b[k] = ""
			}
		}
		b["lang"] = "English"
		return s.create(ws, uid, b, blocks, facts, private)
	}
	version := func(uid, id int64, keys ...string) error {
		for _, k := range keys {
			c, _ := channel(k)
			if err := s.change(ws, uid, id, c.Name+" made by rules", func(db store, p Row) error {
				d, err := document(db, p)
				if err != nil {
					return err
				}
				h, err := s.house(db, ws)
				if err != nil {
					return err
				}
				v, left := h.shape(d, k)
				_, err = putVersion(db, id, v, left)
				return err
			}); err != nil {
				return err
			}
		}
		return nil
	}
	ago := func(id int64, hours ...int64) error { // spreads the history of a piece over the last days
		hs, err := db.All("SELECT id FROM history WHERE piece_id=? ORDER BY n", id)
		if err != nil {
			return err
		}
		for i, h := range hs {
			at := now - hours[min(i, len(hours)-1)]*3600
			if _, err := db.Run("UPDATE history SET created_at=? WHERE id=?", at, h.I("id")); err != nil {
				return err
			}
			if _, err := db.Run("UPDATE pieces SET updated_at=?,created_at=MIN(created_at,?) WHERE id=?", at, at, id); err != nil {
				return err
			}
		}
		return nil
	}

	// the approved one
	id, err := make(who["elena"], Row{"title": "Firing for other potters costs a little more", "reader": "Potters who bring their own work to our kiln", "goal": "Know the new price before they come, and book as usual", "avoid": "unfortunately\nprice increase"}, false, []Row{
		fact("From "+prices.Format(say)+" firing costs €14 a shelf. Until then it costs €12.", "Price list, signed by Olivia"),
		fact("Gas for the kiln costs us 18% more than last year.", "Gas bill, latest quarter"),
		fact("Shelves are booked at the front desk or by phone, 0555 0142.", "Studio"),
	},
		Block{Kind: "heading", About: "The news in one line", Text: "Firing for other potters costs a little more"},
		Block{Kind: "text", About: "What changes and when", Text: "From " + prices.Format(say) + ", firing your own work in our kiln costs €14 a shelf. Until then you pay €12."},
		Block{Kind: "text", About: "Why", Text: "Gas for the kiln costs us 18% more than last year. We carry a part of that ourselves."},
		Block{Kind: "ask", About: "What the reader should do", Text: "Book your shelf as usual at the front desk or by phone, 0555 0142."})
	if err != nil {
		return err
	}
	if err := version(who["elena"], id, "email", "short"); err != nil {
		return err
	}
	if err := s.tx(func(db store) error {
		p, err := piece(db, ws, owner, id)
		if err != nil {
			return err
		}
		h, err := record(db, p, who["mahin"], "Approved", true, "")
		if err != nil {
			return err
		}
		if err := db.Run("DELETE FROM hands WHERE piece_id=?", id); err != nil {
			return err
		}
		return db.Run("UPDATE pieces SET status='approved',live_id=? WHERE id=?", h, id)
	}); err != nil {
		return err
	}
	if err := ago(id, 98, 97, 96, 73); err != nil {
		return err
	}
	// it reached the website; this one is paused, so the demo never calls anybody
	o, err := db.Insert("outlets", Row{"workspace_id": ws, "name": "Website", "address": "https://www.example.com/hooks/texts", "secret": a.Seal("blot_" + platform.Token(24)), "active": 0, "created_at": now - 60*86400})
	if err != nil {
		return err
	}
	if _, err := db.Insert("deliveries", Row{"workspace_id": ws, "outlet_id": o, "piece_id": id, "event": "approved", "snap": db.Int("SELECT live_id FROM pieces WHERE id=?", id), "key": platform.Token(16), "body": "{}", "status": "done", "tries": 1, "note": "Accepted with status 200.", "created_at": now - 73*3600}); err != nil {
		return err
	}

	// waits for approval
	id, err = make(who["elena"], Row{"title": "Two open days at the kiln", "reader": "People in Arden Mill who have never touched clay", "goal": "Come by without booking", "avoid": "free workshop", "out_on": open.AddDate(0, 0, -9).Format(iso)}, false, []Row{
		fact("The studio is open on "+open.Format(say)+" and "+open.AddDate(0, 0, 1).Format(say)+", from 11:00 to 17:00.", "Studio calendar"),
		fact("The kiln is opened at 15:00 on both days.", "Mahin"),
		fact("“You can hear the glaze sing when the air gets in,” says Mahin, who looks after the kiln.", "Said to Elena in the studio"),
		fact("Entry costs nothing. Children come with an adult.", "Olivia"),
	},
		Block{Kind: "heading", About: "Headline", Text: "Two open days at the kiln"},
		Block{Kind: "text", About: "Who, what, when and where", Text: "On " + open.Format(say) + " and " + open.AddDate(0, 0, 1).Format(say) + ", Saltmarsh Pottery opens its doors from 11:00 to 17:00. At 15:00 on both days the kiln is opened while everybody watches."},
		Block{Kind: "quote", About: "Somebody who is responsible", Text: "“You can hear the glaze sing when the air gets in,” says Mahin, who looks after the kiln."},
		Block{Kind: "text", About: "What it costs", Text: "Entry costs nothing. Children come with an adult."},
		Block{Kind: "ask", About: "What the reader should do", Text: "Come by. You do not need to book."})
	if err != nil {
		return err
	}
	if err := version(who["elena"], id, "press", "short"); err != nil {
		return err
	}
	if err := ago(id, 51, 50, 28); err != nil {
		return err
	}
	if _, err := db.Run("UPDATE pieces SET status='review',asked_by=? WHERE id=?", who["elena"], id); err != nil {
		return err
	}
	if _, err := db.Insert("tasks", Row{"workspace_id": ws, "piece_id": id, "user_id": who["mahin"], "what": "Approve", "due": t.AddDate(0, 0, 1).Format(iso), "by_user": who["elena"], "created_at": now - 27*3600}); err != nil {
		return err
	}
	openID := id

	// a brief without text
	bowl, err := make(who["elena"], Row{"title": "Stoneware bowl, sea green", "reader": "People who look for a present in our small shop", "goal": "Buy the bowl at the front desk"}, false, []Row{
		fact("The bowl holds 0.8 litres and costs €38.", "Shop list"), fact("It may go into the dishwasher.", "Glaze test by Mahin")},
		Block{Kind: "text", About: "What it is, in one sentence"}, Block{Kind: "list", About: "Size, care and price"}, Block{Kind: "ask", About: "Where to get it"})
	if err != nil {
		return err
	}
	if err := ago(bowl, 20); err != nil {
		return err
	}
	// a closed one
	closed, err := make(who["elena"], Row{"title": "Ideas for the summer programme", "reader": "Olivia, later", "goal": "Say yes to 1 of the ideas"}, true, nil,
		Block{Kind: "list", About: "First thoughts", Text: "A week for families\nPit firing on the beach\nGlazes from local ash"})
	if err != nil {
		return err
	}
	if err := ago(closed, 30); err != nil {
		return err
	}
	// an answer to a message
	reply, err := make(owner, Row{"title": "Hairline crack in the blue mug", "reader": "Petra Holm, who bought the mug", "goal": "Bring the mug along and choose another one", "message": "Hello, I bought the blue mug at your shop on Saturday. After the second coffee there is a hairline crack from the rim down. I would like my €26 back or another mug. Petra Holm"}, false, []Row{
		fact("We replace a cracked mug within 60 days.", "House rules of the shop"), fact("The front desk is open Tuesday to Saturday from 10:00 to 18:00.", "Studio")},
		Block{Kind: "text", About: "Show that you have understood", Text: "Thank you for writing, and I am sorry about the crack. A mug has to survive the second coffee."},
		Block{Kind: "text", About: "What we can do, and by when", Text: "We replace a cracked mug within 60 days. Bring it along from Tuesday to Saturday between 10:00 and 18:00, and choose another one."},
		Block{Kind: "ask", About: "What happens next", Text: "If you would rather have your €26 back, tell me and I will prepare it."})
	if err != nil {
		return err
	}
	if err := version(owner, reply, "reply"); err != nil {
		return err
	}
	if err := ago(reply, 7, 6); err != nil {
		return err
	}

	// the one on the desk: a draft with everything that can happen to it
	id, err = make(who["elena"], Row{"title": "The Tuesday wheel course is back", "reader": "Guests of earlier courses and people on our waiting list", "goal": "Reserve one of the 6 wheels", "avoid": "last chance\nhurry\nDo not promise that everybody takes home a finished bowl", "out_on": t.AddDate(0, 0, 3).Format(iso)}, false, []Row{
		fact("The course runs on 8 Tuesdays from "+start.Format(say)+", 18:30 to 20:30.", "Studio calendar"),
		fact("There are 6 wheels, one for each guest.", "Studio"),
		fact("The course costs €240. Clay and firing are included.", "Price list, signed by Olivia"),
		fact("Wheels are reserved by phone, 0555 0142.", "Studio"),
	},
		Block{Kind: "heading", About: "The news in one line", Text: "The Tuesday wheel course is back"},
		Block{Kind: "text", About: "What happens, when and for whom", Text: "On " + start.Format(say) + " our wheels start turning again. For 8 Tuesdays, from 18:30 to 20:30, you learn to throw on the wheel. We take 6 customers, so everybody has a wheel."},
		Block{Kind: "text", About: "What it costs and what is included", Text: "The course costs €240, with clay and firing. Until the end of this month you can utilise the early price of €210."},
		Block{Kind: "list", About: "What people learn"},
		Block{Kind: "ask", About: "What the reader should do", Text: "Call 0555 0142 and reserve your wheel."})
	if err != nil {
		return err
	}
	bs, err := db.All("SELECT * FROM blocks WHERE piece_id=? ORDER BY pos", id)
	if err != nil {
		return err
	}
	if err := s.change(ws, who["elena"], id, "Written by the model: What people learn", func(db store, _ Row) error {
		return write(db, bs[3], "Centre a ball of clay\nPull the walls of a cup\nTrim the foot\nPick a glaze", false, 0)
	}); err != nil {
		return err
	}
	if err := version(who["elena"], id, "email", "short"); err != nil {
		return err
	}
	if err := s.change(ws, who["elena"], id, "Text changed: What happens, when and for whom", func(db store, _ Row) error {
		return write(db, bs[1], bs[1].S("text")+" It is the best way to begin with clay.", true, who["elena"])
	}); err != nil {
		return err
	}
	if err := ago(id, 26, 25, 24, 23, 4); err != nil {
		return err
	}
	if err := s.tx(func(db store) error {
		b, err := db.One("SELECT * FROM blocks WHERE id=?", bs[1].I("id"))
		if err != nil {
			return err
		}
		old := b.S("text")
		es := edits(old, "On "+start.Format(say)+" our wheels start turning again. For 8 Tuesdays, from 18:30 to 20:30, you learn to throw on the wheel. We take 6 guests, so everybody has a wheel. It is a good way to begin with clay.")
		if err := s.suggest(db, id, b.I("id"), who["mahin"], "person", "A little closer to how we talk", es); err != nil {
			return err
		}
		_, err = db.Insert("remarks", Row{"piece_id": id, "block_id": bs[2].I("id"), "user_id": owner, "body": "Did we agree on an early price? I cannot find it on the price list.", "created_at": now - 3*3600})
		if err != nil {
			return err
		}
		return db.Run("UPDATE suggestions SET created_at=? WHERE piece_id=?", now-2*3600, id)
	}); err != nil {
		return err
	}
	for _, x := range []Row{
		{"piece_id": id, "user_id": who["elena"], "what": "Write", "due": t.Format(iso), "by_user": owner},
		{"piece_id": id, "user_id": who["mahin"], "what": "Review", "due": t.AddDate(0, 0, 2).Format(iso), "by_user": who["elena"]},
		{"piece_id": id, "user_id": owner, "what": "Publish by hand", "note": "Mailing list and shop window", "due": t.AddDate(0, 0, 3).Format(iso), "by_user": who["elena"]},
		{"piece_id": openID, "user_id": who["elena"], "what": "Collect facts", "due": t.AddDate(0, 0, -2).Format(iso), "by_user": owner, "done": 1},
		{"piece_id": bowl, "user_id": who["elena"], "what": "Write", "due": t.AddDate(0, 0, 1).Format(iso), "by_user": who["elena"]},
		{"piece_id": reply, "user_id": owner, "what": "Write", "due": t.Format(iso), "by_user": owner},
	} {
		x["workspace_id"], x["created_at"], x["told"] = ws, now-50*3600, 1
		if _, err := db.Insert("tasks", x); err != nil {
			return err
		}
	}
	for _, n := range [][3]any{{who["elena"], "Mahin Manager made a suggestion for “The Tuesday wheel course is back”", id}, {who["mahin"], "“Two open days at the kiln” waits for approval", openID}, {owner, "“Two open days at the kiln” waits for approval", openID}} {
		if _, err := db.Insert("notifications", Row{"user_id": n[0], "title": n[1], "href": "/app/pieces/" + (Row{"n": n[2]}).S("n"), "created_at": now - 2*3600}); err != nil {
			return err
		}
	}
	return nil
}
