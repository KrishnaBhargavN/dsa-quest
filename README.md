# DSA Quest

Points for DSA practice, spent on real rewards. Log a problem with a timer, earn points, buy gaming time or food in the shop, and unlock big rewards (a Steam game, a gaming mouse) by stacking good weeks.

One Go binary serves the API under `/api` and the React app for everything else. The app is prebuilt into `web/dist` and embedded, so deploying needs only Go. Tables are created automatically on first request.

## Deploy (about 10 minutes, no code)

1. **Push to GitHub.** In this folder:
   ```sh
   gh repo create dsa-quest --private --source=. --push
   ```
   No `gh`? Create an empty private repo named `dsa-quest` on github.com, then:
   ```sh
   git remote add origin https://github.com/<you>/dsa-quest.git
   git push -u origin main
   ```
2. **Vercel → Add New → Project →** import `dsa-quest`. Before clicking Deploy, open **Environment Variables** and add `APP_PASSWORD` with the password you'll log in with (not one you use anywhere else). Deploy.
3. **Project → Storage → Create Database → Neon.** Pick region **Singapore**, the **Free** plan, create it, then **Connect** it to this project for **Production only**, so preview builds never write real points. This sets `DATABASE_URL` (pooled) and `DATABASE_URL_UNPOOLED` (direct) for you.
4. **Deployments →** the latest one **→ ⋯ → Redeploy**, so the new database variable is picked up.
5. **Settings → Domains →** add `dsa.bhargavnkrishna.site`. In Cloudflare DNS add the CNAME Vercel shows (name `dsa`), proxy status **DNS only** (grey cloud). Wait for the certificate.

Check it: `https://dsa.bhargavnkrishna.site/api/health` should say `"database":"ok"` and `"passwordSet":true`. Then open the site on your phone, log in, and use **Add to Home Screen**.

Functions run in Singapore (`sin1`, set in `vercel.json`) next to the database. If Vercel's Go runtime (beta) ever misbehaves, the `Dockerfile` runs the same app on any container host.

## Rules

| Logged | Points |
| --- | --- |
| Easy / Medium / Hard solved | 5 / 15 / 30 |
| Medium solved in under 25 min | +10 |
| Honest attempt (stuck) | 5 |
| Chess project session | 10 |
| Good week (5 active days, Mon–Sun) | +50 |

A day runs 4 AM to 4 AM IST. Big rewards unlock at 3 and 6 good weeks, counted in total, not in a row. All numbers live in `internal/game/game.go`; shop prices and the mystery-box pool are edited in the app (Shop → Edit rewards and prices).

## Problem list and revisions

The Solve page shows **Next up**: the first unfinished problem of a 151-problem plan (Oct 26 – Dec 20), with a description, two hints and a link. The list lives in `internal/store/problems.json` and is re-applied on every cold start: edit the file to fix wording or add problems, and progress is kept because it's stored in attempts, not in the list. A problem counts as done once any attempt on its link finishes (links are matched however they were copied), or when marked "Done before" (no points). Getting stuck moves it to the redo list, as does a medium that took over 40 minutes.

After finishing a problem you can schedule a revision; due revisions show at the top of the Solve page and on the Calendar page. Your own problems are added at the bottom of the List page.

## Notes

Each problem has one note of up to 10,000 characters, shared by every attempt at it. Write it after finishing a problem, or later from List or History. While you solve a problem again, its note stays behind "Show my note". An attempt logged without a link can't have a note.

## Theory pages

The Theory page has two parts. **My pages** are your own write-ups of a pattern that spans several problems: Markdown, up to 50,000 characters, with a topic and linked problems. A linked problem shows them under "Related theory". **Lessons** are built in, from `internal/lessons`.

- A blind problem can't be linked while its topic is hidden, because the link would give the topic away. If its topic gets hidden again (Undo done before), its links disappear until it's revealed.
- Every save raises the page's version. A save that started from an older version is refused, so an edit made elsewhere is never lost silently.
- Raw HTML in a page is shown as text, and images as links.

## Pages

`/`, `/solve`, `/list`, `/list/<problem>`, `/calendar`, `/theory`, `/theory/<lesson>`, `/theory/new`, `/theory/pages/<page>`, `/shop` and `/history`. The router is `web/src/router.tsx`.

## Connect Claude (MCP)

The app has an MCP server at `/mcp`, so Claude can look up your progress, problems, history, notes, revisions and theory pages. It can also add problems to your list (at the end unless you ask for next up), add to a note, schedule revisions, and create or update theory pages. It can't log attempts, change points, delete anything, edit problems, or replace notes.

1. Make a token: `openssl rand -hex 32`.
2. In Vercel, add it as the environment variable `MCP_TOKEN` (Production), then redeploy.
3. In Claude, open **Customize → Connectors → + Add → Add custom connector**. Enter `https://dsa.bhargavnkrishna.site/mcp`, choose **API key** as the sign-in method, paste the token, and send it as **Authorization: Bearer**.
4. Ask Claude "what's my next DSA problem?".

Claude connects from Anthropic's servers, so this works only with the deployed site, not `localhost`. Anyone with the token can read your data: to revoke it, change `MCP_TOKEN`, redeploy, then remove the connector and add it again. The tools are in `internal/api/mcp.go` and `internal/api/mcp_theory.go`.

## Environment

| Variable | Needed | What |
| --- | --- | --- |
| `APP_PASSWORD` | yes | Your login password |
| `DATABASE_URL` | yes | Postgres URL; set by the Neon integration (pooled) |
| `MCP_TOKEN` | no | Turns on the MCP server for Claude; at least 32 characters |
| `PORT` | no | Set by Vercel; defaults to 8080 |

## Local development

```sh
# terminal 1: API (any Postgres works, e.g. a Neon dev branch)
DATABASE_URL=postgres://... APP_PASSWORD=dev go run .
# terminal 2: frontend with hot reload, proxies /api to :8080
cd web && npm install && npm run dev
```

After changing the frontend, rebuild it so the Go binary embeds the new version, then commit `web/dist`:

```sh
cd web && npm run build
```

Tests (the API tests need a throwaway database and wipe it):

```sh
go test ./internal/game/
TEST_DATABASE_URL=postgres://...test-db... go test ./...
```

## Backups

Neon's free plan keeps 6 hours of history. Now and then, run `pg_dump` against the direct connection string (`DATABASE_URL_UNPOOLED` in Vercel's env vars).
