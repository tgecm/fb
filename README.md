# Facebook Page Dashboard — facebook.crossmart.shop

Standalone admin dashboard for one Facebook Page (E-commerce Myanmar,
Page ID 114696028361186). Built for the Meta App Review of the SarPyan app
(App ID 1181819004186961): it gives reviewers a real end-to-end UI for
`pages_read_engagement` (list the Page's own posts with engagement) and
`pages_manage_posts` (publish a post only when the owner asks in the
Dashboard). Separate project — NOT combined with the SarPyan Dashboard,
CrossMart, or fb_agent.

## Stack

- Frontend: React + Vite (`frontend/`), built to `frontend/dist/`
- Backend: Go 1.23 (`backend/`, stdlib + `golang.org/x/crypto` for bcrypt),
  serves the built frontend and proxies Graph API v27.0 server-side only
- No secrets in code or git. No tokens in localStorage or URLs.

## VPS layout (teleshop, 139.180.156.116)

- Code/binary: `/opt/facebook-dashboard/` (binary `facebook-dashboard`)
- Backend source: `/opt/facebook-dashboard/backend/` (`main.go`, `go.mod`, `go.sum`)
- Frontend build: `/opt/facebook-dashboard/frontend/dist/`
- Env file: `/opt/facebook-dashboard/facebook.env` (0600, root only)
- Port: `127.0.0.1:8110` (SarPyan is 8100, fb_agent is 8002, CrossMart live is 8003/8004 — untouched)
- Service: `facebook-dashboard.service` (same pattern as `sarpyan.service`)
- nginx: `/etc/nginx/sites-available/facebook.crossmart.shop`
  (also added to the shared `00-acme-challenge` vhost server_name list)
- TLS: Let's Encrypt via certbot `--nginx` (same as sarpyanapi.crossmart.shop)

## Env file (`/opt/facebook-dashboard/facebook.env`)

```
PORT=8110
ADMIN_EMAIL=maunglenn@gmail.com
ADMIN_PASSWORD_HASH=<bcrypt hash — set at deploy time, never in git>
FB_PAGE_ACCESS_TOKEN=<legacy env token — fallback seed only; Pages are now stored in SQLite>
FB_PAGE_ID=114696028361186
FB_PAGE_NAME=E-commerce Myanmar
FB_APP_ID=1181819004186961
FB_APP_SECRET=<optional — enables debug_token scopes + webhook signature check; leave unset if unknown>
FB_WEBHOOK_VERIFY_TOKEN=<random token in env on VPS, never in git>
FB_TOKEN_ENCRYPTION_KEY=<base64 32-byte key in env on VPS, never in git>
DB_PATH=/opt/facebook-dashboard/facebook.db
STATIC_DIR=frontend/dist
```

## Database (SQLite, since 2026-12-04)

Pure-Go `modernc.org/sqlite` (no CGO). DB file `/opt/facebook-dashboard/facebook.db` (0600, WAL mode). Tables: `pages` (page_id, name, category, followers, picture_url, token_encrypted AES-256-GCM, token_last4, permissions_json, last_checked_at), `conversations`, `messages` (message_id unique), `settings` (facebook_prompt, messenger_prompt). Page tokens are validated live before saving and stored encrypted — only the last 4 chars are ever shown. Validation is debug_token-first (scopes + Page ID, no pages_read_engagement needed on the token itself); /me is best-effort enrichment only, and a token that is valid but lacks critical permissions returns 200 with missing + can_save=false instead of a generic 502. If no Page is stored, `/api/pages` returns `{"pages":[]}` and the Dashboard prompts to Add New Page.

## Webhook (ready, NOT activated in Meta)

`GET /webhook/meta` (subscribe verification vs `FB_WEBHOOK_VERIFY_TOKEN`) and `POST /webhook/meta` (HMAC-SHA256 signature check vs `FB_APP_SECRET` when set; stores incoming Messenger messages). Do NOT change the Meta app webhook URL to this yet — the old fb_agent webhook is still the live one.

After editing the env file: `systemctl restart facebook-dashboard.service`

## PC commands (on Dell-XPS, ~/bin, in PATH)

- `commit-facebook ["message"]` — commit + push this project to GitHub tgecm/facebook (main). GitHub only, does not deploy to the VPS.
- `pull-facebook` — pull the latest code from GitHub into /home/meriko/facebook.
- `sync-facebook` — build the frontend, sync frontend + backend to the VPS, rebuild the Go backend there and restart facebook-dashboard.service. Never touches facebook.env or facebook.db on the VPS.

## Rebuild / redeploy

```bash
# from this VM:
rsync -avz --delete -e "ssh -i /home/hatch/.ssh/id_ed25519_2fa_bypass -p 2223 -o ProxyCommand=\"python3 /home/hatch/workspace/tailscale_ssh_proxy.py %h %p\" -o UserKnownHostsFile=/home/hatch/.ssh/known_hosts" ~/workspace/facebook-dashboard/frontend/dist/ root@100.97.145.58:/opt/facebook-dashboard/frontend/dist/
rsync -avz --delete -e "ssh -i /home/hatch/.ssh/id_ed25519_2fa_bypass -p 2223 -o ProxyCommand=\"python3 /home/hatch/workspace/tailscale_ssh_proxy.py %h %p\" -o UserKnownHostsFile=/home/hatch/.ssh/known_hosts" ~/workspace/facebook-dashboard/backend/ root@100.97.145.58:/opt/facebook-dashboard/backend/
# on the VPS:
export PATH=$PATH:/usr/local/go/bin
cd /opt/facebook-dashboard/backend
GOPROXY=https://proxy.golang.org,direct go mod tidy
go vet ./... && go build -o /opt/facebook-dashboard/facebook-dashboard .
systemctl restart facebook-dashboard.service
```

Frontend rebuild (local): `cd frontend && npm install && npm run build`

## Finish TLS (once DNS is live)

The DNS A record `facebook.crossmart.shop -> 139.180.156.116` was NOT
resolving publicly at deploy time (2026-12-04 ~17:36 Yangon), so certbot
failed with NXDOMAIN and rolled back cleanly. After the record propagates:

```bash
certbot --nginx -d facebook.crossmart.shop --non-interactive --agree-tos
nginx -t && systemctl reload nginx
```

## Token status (verified live 2026-12-04, 21:57 Yangon)

The stored Page token for E-commerce Myanmar (ID 114696028361186) is
VALID and never-expiring (debug_token expires_at 0, type PAGE,
profile_id 114696028361186, app SarPyan) with all 7 scopes granted:
pages_show_list, business_management, pages_messaging,
pages_read_engagement, pages_manage_metadata, pages_manage_posts,
public_profile. It was generated in Graph API Explorer (short-lived
by nature) — for a permanent token the user should still generate a
System User token, Never expiring, for this Page with the same 7
permissions and paste it into Add New Page himself (never in chat).
No new token is needed for the Dashboard to work today.

Known Meta limit, NOT a token problem: with pages_read_engagement
still Standard Access (App Review pending), Graph refuses the
likes/comments/reactions sub-edges with code 10 even though the scope
is granted. The posts list therefore uses safe fields only
(id/message/created_time/permalink_url/full_picture/shares) and fetches
engagement best-effort; comments need pages_read_user_content, which
was removed from the submission. Like/comment counts return once App
Review grants Advanced Access. Do NOT publish a test post to the real
Page without the user's explicit approval.

## Fixes 2026-12-04 21:57 Yangon (posts + Messenger + sending)

- Posts: the list used to request likes/comments/reactions in the main
  /posts call, which Meta refuses with 400 code 10 (see Token status
  above) and failed the whole list. The list now uses safe fields only
  and fetches engagement best-effort; a refusal returns the posts plus
  a note instead of a generic 502. Graph errors are now logged and
  returned specifically (code + subcode + message, never the token).
- Messenger: conversation ids are "t_<digits>" and the router only
  accepted digits/psid:, so opening a conversation 404'd "Not found."
  and messages were never stored (0 rows). validConvID now accepts
  "t_..."; the messages field syntax was also wrong
  ("messages{...}.limit(50)" is a Graph syntax error, code 2500) and
  is now "messages.limit(50){...}". Post ids "<page>_<post>" are now
  accepted too (validPostID). Messenger errors no longer wipe the
  conversation list — they show only in the chat pane.
- Validation: debug_token user_id is the owning user/system user, not
  the Page ID (profile_id is). A non-PAGE token (System User) is now
  exchanged via /me/accounts for the Page token, or rejected with a
  clear "this is a System User token, not a Page token" message.
- Sending: POST /api/pages/{pageId}/conversations/{convId}/messages
  {message 1-2000 chars}, admin only, resolves the recipient PSID
  from the stored conversation, sends via POST /me/messages, stores
  the outgoing message (direction "out"), and returns specific Graph
  errors. Reply box added to the Messenger chat pane. No live test
  message was sent; the user tests sending himself by replying to a
  recent conversation. Note: pages_messaging is Standard Access only
  until App Review passes, so replies to non-role customers may still
  fail with Meta code 10 until Advanced Access is granted.

## Verified live (2026-12-04, after SQLite expansion)

- `GET /health` returns `{"status":"ok"}`; service + nginx active
- Login page serves (200); wrong password 401; correct login 200 + httpOnly
  session cookie; `/api/me` 200; logout invalidates the session (401 after)
- Unauthenticated `/api/pages` returns 401
- `GET /api/pages` returns `{"pages":[]}` (empty — no Page stored yet, old env token did not seed, so the Dashboard now prompts to Add New Page instead of 503)
- `GET/PUT /api/settings/prompts` round-trips live (test prompts saved then cleared back to empty)
- `GET /api/pages/114696028361186/conversations` returns `{"conversations":[]}` with a stored-only note
- `GET /webhook/meta` with a wrong verify token returns 403
- SarPyan API (`:8100/health`) still healthy after deploy; nginx config test OK
- NOT verified: real posts list / post publish / Messenger sync (blocked on a Page token with the required permissions — the user must paste one into Add New Page)

## API

- `GET /health`
- `POST /api/login` {email, password} — 5 attempts/min/IP, bcrypt, httpOnly cookie
- `POST /api/logout`, `GET /api/me`
- `GET /api/pages`, `POST /api/pages/validate` {token}, `POST /api/pages` {token}, `DELETE /api/pages/{page_id}`
- `GET /api/pages/{page_id}/permissions`, `POST /api/pages/{page_id}/permissions/recheck`
- `GET /api/pages/{page_id}/conversations`, `GET /api/pages/{page_id}/conversations/{conversation_id}/messages`, `POST /api/pages/{page_id}/conversations/{conversation_id}/messages` {message 1-2000 chars} — sends a Messenger reply, stores it as direction "out"
- `GET/PUT /api/settings/prompts` {facebook_prompt, messenger_prompt} (max 8000 chars each)
- `GET/POST /webhook/meta` (Meta webhook, ready but not activated)
- `GET /api/pages/{page_id}/posts`
- `GET /api/pages/{page_id}/posts/{post_id}`
- `POST /api/pages/{page_id}/posts` {message (1–2000 chars), link? (public http/https only)}
