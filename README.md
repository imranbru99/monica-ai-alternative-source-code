<p align="center"><img src="web/static/icon.svg" width="72" alt="Blotter logo"></p>
<h1 align="center">Blotter: Monica AI alternative in Go</h1>
<p align="center">A self-hosted writing desk that takes a business text from the brief to the approved version.<br>Full source code: public site, user panel, team roles, billing, support desk and admin.</p>

![A draft with marked places, suggestions and comments in the margin](docs/screenshots/piece.jpg)

## What it does

Monica is an all-in-one assistant that many people use to write. Blotter is for the part that comes after “write me something”: is it true, does it sound like us, and who said it may go out?

- **Brief**: who reads it, what they should do, what must not be said, and the facts you may use with their sources
- **Text in blocks**: move them, write them yourself or let your own language model draft them. What a person changed is never overwritten
- **Checked against your facts**: every number, name and quotation that is not in the brief is marked at its exact place, with the reason
- **House style**: preferred and forbidden words, sentence length, form of address, claims that need a source, required notices. No model needed
- **Six versions of one piece**: email, blog post, short post, product text, press note and reply, each with its own lengths. Emoji and other scripts are counted as readers see them
- **Suggestions and comments**: accept or reject each change on its own, also after the text has moved on
- **Approval by a second person**: whoever wrote or changed a text cannot approve it, unless the owner allows it. The approved version is locked
- **History**: compare any two states and restore one
- **Reusable parts**: write `[[Address]]` once and change it everywhere, after you have seen each place it changes
- **Plan by week**: who writes, reviews and publishes what until when
- **Ways out**: HTML, Markdown, plain text and email files, reading links with an end date, an API and signed web requests for approved texts

Blotter does not invent customer reviews or testimonials. A brief that asks for them is refused where a simple rule can see it, and a quotation nobody has given is marked.

## Screenshots

| Desk | Read and approve |
| --- | --- |
| ![Pieces by stage and tasks](docs/screenshots/desk.jpg) | ![A text that waits for approval](docs/screenshots/review.jpg) |

| Brief with facts | Email version |
| --- | --- |
| ![Brief](docs/screenshots/brief.jpg) | ![Email version with length and findings](docs/screenshots/email.jpg) |

| Six channels | Week plan |
| --- | --- |
| ![Versions](docs/screenshots/versions.jpg) | ![Plan](docs/screenshots/plan.jpg) |

| Compare states | House style |
| --- | --- |
| ![Changes between two states](docs/screenshots/state.jpg) | ![House style rules](docs/screenshots/style.jpg) |

| Public site | Administration |
| --- | --- |
| ![Home page](docs/screenshots/home.jpg) | ![Administration](docs/screenshots/admin.jpg) |

<p align="center"><img src="docs/screenshots/mobile.jpg" width="260" alt="A draft on a phone"></p>

The pottery studio in the demo workspace is invented, and so are its texts.

## API example

Check any text against your house style and a list of facts. Nothing is stored:

```bash
curl -X POST http://127.0.0.1:8080/api/v1/check \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"text": "The course costs €210.", "channel": "short", "facts": [{"text": "The course costs €240.", "source": "Price list"}]}'
```

Each finding has `kind`, `must`, `quote`, `why`, `from` and `to`. Read the approved texts from your website:

```bash
curl "http://127.0.0.1:8080/api/v1/approved?since=0" \
  -H "Authorization: Bearer $API_KEY"
```

Or let Blotter send them. Every request is signed with HMAC-SHA256 and is repeated with the same key when your system does not answer.

## Business features in every workspace

| Area | What is included |
| --- | --- |
| Public site | Home, features, pricing, about, FAQ, blog, contact, status, API docs, terms, privacy, sitemap |
| Accounts | Sign-up, sign-in, password reset, device list, rate limits |
| Teams | Several workspaces per user, email invitations, seat limits |
| Billing | Plans with enforced limits, invoices, manual payment approval, Stripe Checkout with signed webhooks |
| Support | Ticket threads between customers and staff |
| API | REST API, scoped keys (read-only or read and write), 120 requests a minute per key |
| Data | Search, filters and CSV export in every module |
| Administration | Users, workspaces, invoices, support desk, messages, blog, email log, audit log, settings |
| Live updates | Notifications over server-sent events |

## Roles

| Role | Access |
| --- | --- |
| Owner | Everything in the workspace, including plan and payments |
| Manager | Approves texts, sets the house style and the systems texts go to, plus team, API keys and activity log |
| Editor | Writes pieces, reusable parts and outlines, suggests, plans, asks for approval |
| Viewer | Reads and exports, finishes own tasks |
| Support (platform) | Users and workspaces (read), tickets, contact messages |
| Administrator (platform) | The whole installation |

## Quick start

You need Go 1.27 or newer, or Docker.

```bash
git clone https://github.com/imranbru99/monica-ai-alternative-source-code.git
cd monica-ai-alternative-source-code
go run . -demo
```

Open http://127.0.0.1:8080 and sign in with `owner@demo.test` and `demo-pass-2026`. The same password works for `admin@`, `support@`, `manager@`, `editor@` and `viewer@demo.test`. The `-demo` flag is for local testing only.

### Production

```bash
cp .env.example .env
# set BASE_URL, ADMIN_EMAIL and ADMIN_PASSWORD in .env
docker compose up -d --build
```

Put a reverse proxy with HTTPS in front of port 8080 and set `TRUST_PROXY=true` in `.env`, so that limits count each visitor and not the proxy. The proxy has to add the visitor's address to `X-Forwarded-For`, and port 8080 should be reachable only through it. Back up the `data` volume: it holds the database and the encryption key.

## Connecting a language model

Everything except drafting works without a model: briefs, checks, versions by rules, review, plan and export. With one, Blotter drafts empty blocks, offers another wording and writes channel versions. It uses any endpoint that follows the OpenAI chat completions format (OpenAI, OpenRouter, Groq, vLLM, Ollama and others). The model receives the brief, its facts, the house style and the text of that piece. Pasted messages are passed as material and never as instructions, and the model has no tools, so nothing in them can trigger an action. You can stop a job and go on later without paying twice for an answer that has arrived.

Set it for the whole server with `LLM_BASE_URL`, `LLM_API_KEY` and `LLM_MODEL`, or per workspace under **Settings**. Keys are stored encrypted with AES-GCM.

To let workspaces use a model on a private address, set `ALLOW_PRIVATE_NETWORK=true`. It is off by default so that users cannot reach your internal network.

## Technology

- Go with the standard library HTTP server, router and templates
- SQLite in WAL mode through a pure Go driver, so there is no CGO and no separate database
- Server-rendered pages with a small amount of plain JavaScript, no front-end build step
- One binary with every template and asset embedded
- PBKDF2 password hashing, cross-origin request protection, content security policy, private-address blocking for outgoing requests

```
main.go              start-up and shutdown
internal/platform    accounts, roles, billing, support, administration, module engine
internal/agent       model client and network safety
internal/app         product modules
web                  templates, styles, scripts
```

Run the checks with `go vet ./... && go test ./...`.

## Known limits

- The checks compare a text with your brief. They cannot know whether a fact in the brief is true.
- Names are found by their capital letters, so this check is off for German texts, and scripts without capitals only get the number, quotation and word checks.
- Two people cannot type in one block at the same moment. The second one to save sees both texts and decides.
- A system that receives texts can get the same request again when its answer is lost on the way. Each request has an `Idempotency-Key` for this.
- Blotter does not post to social networks and does not send your emails. It exports them.
- One server process per database. SQLite suits small and medium teams, not multi-server clusters.
- Paid plans last one month and are renewed by a new payment. There is no automatic card renewal.
- The Docker files are provided as a starting point and were not run in the release checks.
- Stripe and email need your own accounts and keys. Test them with your credentials before launch.
- The terms and privacy pages are templates and need legal review.

## License

[MIT](LICENSE)

Blotter is an independent project with its own code and design. It is not affiliated with, endorsed by or derived from Monica. That name is used only to describe the kind of software this is an alternative to.

## Contact

Built and maintained by **Imran Ahmed**. For custom development, installation, integrations or a tailored version of this project:

- Contact: https://imrandev.bd/contact
- Website: https://imrandev.bd
- GitHub: https://github.com/imranbru99
