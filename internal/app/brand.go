// Package app contains the product modules.
package app

import "github.com/imranbru99/monica-ai-alternative-source-code/internal/platform"

// Brand is the product description used on every page.
var Brand = platform.Brand{
	Name: "Blotter", Tagline: "From brief to approved text",
	Description: "Blotter is a self-hosted writing desk for small businesses. A piece starts with a brief and its facts, grows block by block, is checked against your house style, and is locked when a second person approves it. One piece becomes an email, a blog post, a short post, a product text, a press note or a reply.",
	Repo:        "https://github.com/imranbru99/monica-ai-alternative-source-code",
	Features: []platform.Feature{
		{Icon: "file", Title: "A brief with facts", Text: "Who reads it, what they should do, what must not be said, and the facts you may use with their sources."},
		{Icon: "layers", Title: "Block by block", Text: "Move blocks, write them yourself or let your own language model draft them. What a person changed is never overwritten."},
		{Icon: "check", Title: "Checked against your facts", Text: "Every number, name and quotation is compared with the brief. What is not in there is marked at the exact place, with the reason."},
		{Icon: "book", Title: "House style that explains itself", Text: "Preferred words, sentence length, form of address, claims that need a source and required notices. No model needed."},
		{Icon: "share", Title: "One piece, six channels", Text: "Email, blog post, short post, product text, press note and reply, each with its own lengths. Emoji and other scripts are counted as readers see them."},
		{Icon: "users", Title: "Suggestions, one at a time", Text: "Colleagues comment and suggest. Each change is accepted or rejected on its own, even when the text has moved on."},
		{Icon: "shield", Title: "Four eyes", Text: "Whoever wrote or changed a text cannot approve it. The approved version is locked, and the history compares and restores every state."},
		{Icon: "clock", Title: "A plan for the week", Text: "Who writes, reviews and publishes what until when, next to the pieces that go out."},
		{Icon: "plug", Title: "Ready for your website", Text: "Export HTML, Markdown, plain text or an email file. Other systems read approved texts through the API or get a signed request."},
	},
	FAQ: []platform.QA{
		{Q: "Do I need a language model?", A: "No. Briefs, blocks, outlines, house style, checks, versions by rules, review, plan, reusable parts and export work without one. With a model you can also have blocks and versions drafted and ask for another wording. Any OpenAI-compatible service or a local one works."},
		{Q: "Does it post to social networks?", A: "No. Blotter prepares the text and keeps the approved version. You publish it yourself, or your own system fetches it through the API or a signed request."},
		{Q: "Can it write customer reviews for me?", A: "No. Blotter does not make up opinions, reviews or testimonials. A brief that plainly asks for them is refused, and a quotation that is not in your facts is marked. These are simple rules: they do not catch every wording, so the approver has to look too."},
		{Q: "Does it check whether my facts are true?", A: "No. It checks whether the text agrees with the facts you entered. Numbers written as words are not compared, and in German names are not checked because every noun has a capital."},
		{Q: "What happens when two people edit the same block?", A: "Nothing is lost. The second person sees both texts side by side and decides: keep the other one, make a suggestion, or save their own."},
		{Q: "What about instructions hidden in a pasted message?", A: "Messages and facts are handed to the model as material, and the model has no tools: its answer can only become text or a suggestion on this piece. A model can still be influenced in its wording, so read what it writes."},
		{Q: "Is it connected to Monica?", A: "No. Blotter is independent software for similar work. It is not made or endorsed by the makers of Monica."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "Sheet", Blurb: "For one writer and one reader.", Limits: map[string]int64{"pieces": 10, "asks": 50, "seats": 2}, Perks: []string{"10 new pieces a month", "50 model requests a month", "2 seats", "All checks and exports"}},
		{Key: "desk", Name: "Desk", Blurb: "For a small team that writes every week.", Price: 1900, Limits: map[string]int64{"pieces": 200, "asks": 2000, "seats": 12}, Perks: []string{"200 new pieces a month", "2,000 model requests a month", "12 seats", "All checks and exports"}},
		{Key: "house", Name: "House", Blurb: "For companies and agencies.", Price: 7900, Limits: map[string]int64{"pieces": -1, "asks": -1, "seats": -1}, Perks: []string{"Unlimited pieces", "Unlimited model requests", "Unlimited seats", "All checks and exports"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/pieces", Label: "Pieces", Icon: "file", Min: "viewer"}, {Href: "/app/plan", Label: "Plan", Icon: "clock", Min: "viewer"}, {Href: "/app/parts", Label: "Reusable parts", Icon: "layers", Min: "viewer"}, {Href: "/app/stylerules", Label: "House style", Icon: "book", Min: "viewer"}, {Href: "/app/house", Label: "Lengths and names", Icon: "check", Min: "viewer"}, {Href: "/app/outlines", Label: "Outlines", Icon: "list", Min: "viewer"}, {Href: "/app/outlets", Label: "Where texts go", Icon: "plug", Min: "manager"},
	},
	Metrics:   map[string]string{"pieces": "new pieces", "asks": "model requests"},
	About:     []string{"A blotter lies on the desk under everything you write. It catches what is too much and keeps the page clean.", "We think a business text should be easy to trust: every number comes from somewhere, somebody else has read it, and everyone can see which wording is the approved one."},
	DocsIntro: "Read approved texts, start pieces and check any text against your house style from your own programs.",
}
