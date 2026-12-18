# Cutover checklist: AWS EC2 → Railway (manual)

This file is an ordered manual checklist for switching production from the
old AWS/EC2 deployment (GitHub Actions OIDC + SSM/SSH, systemd units, nginx)
to Railway. It is Phase 5 of issue #46.

Gate: **do not merge this PR until the Railway/Docker path
(Phases 1–4) is verified live and passing the smoke checks in step 1.**
Phase 5 only removes old deployment files; it proves nothing about Railway
by itself.

Important: **no code in this repository deletes AWS resources.** Step 4 is
performed manually by an operator in the AWS console/CLI and in GitHub
repository settings. Nothing in this branch runs AWS deletion commands.

Before starting:

- [ ] Record: the commit SHA deployed to Railway, the Railway app and
  Postgres service names/URLs, the current EC2 instance id, and where the
  custom domain (if any) is pointed.
- [ ] Keep the EC2 instance and its database running and untouched until
  step 5's soak condition is met. It is the rollback target.
- [ ] Take database URLs and credentials from the Railway/AWS consoles at
  the time of use. Never commit them, and never paste them into this file
  or a ticket.

## 1. Verify Railway (before changing traffic or touching AWS)

Complete every item against the deployed Railway build:

- [ ] Railway app service is running the intended commit (no crash loop),
  and the Railway Postgres service is reachable. App logs show the database
  opening and the startup schema/seed completing without error.
- [ ] `GET /healthz` on the API service returns `200 OK`. If the public
  frontend origin routes API calls under `/api`, confirm the public
  equivalent (for example `/api/healthz`) also returns `200 OK`.
- [ ] Frontend loads from the public Railway URL: page and assets load (no
  blank page, no 404s), and a session can be established.
- [ ] `/api` works with a session: for example `GET /sources`,
  `GET /interests`, and `GET /today` (or `/build-feed`) succeed against the
  Railway database.
- [ ] In-process daily refresh: confirm the deployed build (Phases 1–4)
  runs the feed refresh in-process daily at 06:00, and record which
  timezone that 06:00 is in. Do not assume the old EC2 server-local time
  carries over. Confirm a scheduled run is logged, or run/observe one
  manually if waiting for 06:00 is impractical.
- [ ] Resnik interest change: with a session, change an interest (active
  and/or main) through the UI or `POST /change-interests`. It must complete
  without a 500, the Python Resnik scoring (`internal/database/resnik.py`,
  WordNet data) must run inside the Railway image, and the resulting
  feed/scores must reflect the change.

If any item fails: stop. Stay on AWS, fix Railway, and do not merge
Phase 5 or delete anything in step 4.

## 2. Choose and apply the data path

Pick exactly one. Record the choice and date here in the cutover ticket,
not in this file.

### Option A — `pg_dump` export/import (keeps existing data)

Keeps users/sessions (the `users` token rows), sources, interests,
articles, and per-user state (`user_sources`, `user_interests`,
`user_articles`).

- [ ] Export from the EC2 Postgres and import into Railway Postgres, using
  connection URLs taken from the consoles (placeholders only here):

  ```sh
  # Plain-SQL dump:
  pg_dump '<old-database-url>' -f pocket-news-backup.sql
  psql '<railway-database-url>' -f pocket-news-backup.sql

  # Or, custom-format dump: pg_dump -Fc ... followed by pg_restore.
  ```
- [ ] Import into an **empty** Railway database, before the app first
  creates its schema and seed data in it. The startup seed inserts rows
  with freshly generated UUIDs, so importing old rows into an
  already-seeded database collides on unique constraints (for example
  source URL, interest keyword). If the step 1 verification already
  started the app against the target database, empty/reset it first, then
  import, then start the app.
- [ ] Startup is safe to re-run afterwards: the schema uses
  `CREATE TABLE IF NOT EXISTS` and the seed uses
  `ON CONFLICT DO NOTHING`, so it will not overwrite imported rows.
- [ ] Verify row counts match between old and Railway Postgres for at
  least `users`, `sources`, `interests`, `articles`, and `user_articles`,
  and that an existing session/preferences survive.
- [ ] Store the dump somewhere private, out of the repository. Delete it
  after the soak period in step 5, per your retention needs.

Writes made to the EC2 database after the export are not in the dump.
Repeat the export/import (during a quiet window) if the gap matters.

### Option B — Fresh start via seed (loses existing data)

- [ ] Start the app against an empty Railway Postgres. Startup creates the
  schema and inserts only the seed sources and interests.
- [ ] Accept the loss: all users/sessions, per-user source and interest
  preferences, articles, read state, and scores are gone. Users get new
  sessions and default preferences.
- [ ] Re-run step 1's checks against this fresh database.

## 3. Switch traffic / DNS (if any)

Skip this step entirely if nothing points at the EC2 host (for example,
only a `*.up.railway.app` URL is shared).

- [ ] Ahead of the window, lower the DNS TTL for the custom domain if your
  registrar/DNS allows it, so the switch (and any rollback) propagates
  quickly.
- [ ] Point the custom domain (CNAME/A record, exactly as your DNS
  provider requires) at the Railway public domain, and confirm TLS is
  served by Railway for that hostname.
- [ ] Re-run the step 1 checks against the custom domain: `/healthz`,
  frontend, `/api`, interest change.
- [ ] Leave EC2 and its DNS records otherwise untouched as the rollback
  target.

## 4. Delete AWS resources — manual steps only, last

No code performs these deletions. An operator does them in the GitHub and
AWS consoles (or AWS CLI):

- [ ] GitHub repository/environment (`production`) variables: delete
  `DEPLOY_AWS_ROLE_ARN`, `DEPLOY_AWS_REGION`, `DEPLOY_HOST`,
  `DEPLOY_USER`, and `DEPLOY_GOARCH` if set.
- [ ] GitHub repository/environment (`production`) secrets: delete
  `DEPLOY_SSH_KEY` and `DEPLOY_KNOWN_HOSTS`.
- [ ] AWS IAM: delete the deploy role that GitHub Actions assumed via OIDC
  (the role named by the deleted `DEPLOY_AWS_ROLE_ARN` variable). First
  confirm no other workflow or system uses that role, and check its trust
  policy so you are deleting the intended role.
- [ ] AWS EC2: terminate the Pocket News instance. Before terminating,
  take a final database dump and/or instance snapshot if you want a
  retention copy. Delete attached resources only if they were created
  solely for this deployment and are no longer needed (for example an
  Elastic IP, a dedicated security group, or a key pair), verifying each
  one first.
- [ ] Confirm nothing else references the old host. Session Manager (SSM
  SSH) is a managed AWS feature; there is no separate SSM resource from
  this deployment to delete beyond the instance/role above.

Do not do any of this until steps 1–3 pass and the soak condition in
step 5 is met. Deleting the GitHub variables/secrets or the IAM role
breaks the old deploy path, which is part of your rollback options until
then.

## 5. Rollback

- [ ] Keep EC2 running, with its database and its nginx/systemd setup
  intact, until Railway has passed step 1 **and** one scheduled 06:00
  in-process refresh has run successfully (soak condition).
- [ ] If Railway fails before the DNS switch: stay on AWS. Fix Railway and
  repeat from step 1. Do not merge Phase 5 and do not delete AWS resources.
- [ ] If Railway fails after the DNS switch: point DNS back to the EC2 host
  (step 3, reversed). The running EC2 deployment is unaffected by merging
  Phase 5; merging only removes deployment files from the repository.
- [ ] If the Phase 5 branch has been merged and you need the old pipeline
  back: revert the Phase 5 commit(s) on GitHub (this restores
  `.github/workflows/deploy.yml` and the `deploy/` tree), then re-check
  that the `DEPLOY_*` variables/secrets and IAM role still exist before
  relying on it — which is why step 4 comes last.
- [ ] Data divergence warning: after traffic switches, new writes live
  only in the Railway database. Rolling back to EC2 loses those writes
  unless you export the Railway database first and decide how to
  reconcile. Decide this before rolling back a live system, not during.

## Done when

- [ ] Step 1 passes on the custom domain (or public Railway URL, if no
  custom domain), including one successful 06:00 in-process refresh.
- [ ] The chosen data path from step 2 is verified (row counts for
  Option A, fresh seed acknowledged for Option B).
- [ ] Step 4's manual deletions are confirmed in GitHub settings and the
  AWS console, and the old dump/snapshot retention decision is recorded.
