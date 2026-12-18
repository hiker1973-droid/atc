# Pilot records site: sign-in and upload

The pages are built by `../site_build.py` into `Desktop\SKYEYE ATC Dev\Pilot Site Preview`. This folder holds what
puts them online on Cloudflare Pages behind "Sign in with Discord".

- `functions/_middleware.js` runs in front of every page: no Discord sign-in, no page. Access follows the Discord
  role. Elements the builder marks `data-lso` (ratings, the readiness tab, the Report tab) and every `report.pdf`
  are removed for anyone without an LSO role.
- `publish.cmd` rebuilds the site and uploads it.
- `.dev.vars` (not committed) holds the settings for a local run: `npx wrangler pages dev "<site folder>"`.

## One-time setup

1. Discord developer portal -> New Application -> OAuth2: copy the Client ID and Client Secret, and add the
   redirect `https://<project>.pages.dev/auth/callback` (and `http://127.0.0.1:8788/auth/callback` for local tests).
2. `npx wrangler login` in this folder (opens a browser).
3. `npx wrangler pages project create vmfa225-pilots --production-branch main`
4. Set each secret with `npx wrangler pages secret put <NAME> --project-name vmfa225-pilots`:
   `DISCORD_CLIENT_ID`, `DISCORD_CLIENT_SECRET`, `GUILD_ID`, `MEMBER_ROLE_ID`, `LSO_ROLE_IDS`, `SESSION_SECRET`.
5. `publish.cmd`

## Command page and region switching

`command.html` (command role only; refused to everyone else by `functions/_middleware.js`) holds pilot readiness with
each pilot's reports, a read-only copy of the Readback fleet, and "Switch ATC region".

Switching never opens the LAN to the internet:

1. Command picks a server and a region on the page. The request is stored in the `QUEUE` store (a Cloudflare KV
   namespace bound in `wrangler.toml`).
2. The task **Readback Region Switch** runs `switch_agent.py` on the dev box every minute. It calls out to the site
   with its own key (`%USERPROFILE%\readback-pilot-site-agent.txt`, the site's `AGENT_KEY` secret), reports what each
   server is running and who is flying, and collects any request.
3. It stops the regions running on that server and starts the one asked for, through the dev box's launcher, then
   reports the outcome. The page shows it in the switch log.

Safeguards: only the servers and regions the dev box itself listed; a second confirmation when squadron pilots are
flying on that server; a request made with nobody flying is refused if someone has taken off since; no requests are
taken when the dev box has been silent for 10 minutes; every switch is logged with who asked.

To turn switching off, disable the task. Log: `Reports\_data\pilot-site-switch.log`.
Test without touching a server: `python -I switch_agent.py --dry-run --once-verbose`.
