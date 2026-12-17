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
