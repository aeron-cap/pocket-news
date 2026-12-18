# Pocket News is a link aggregator for tech news.

> This is a very early stage project, I still need to ask permission for some of the sources I want to fetch, and I need to add more features to make it more useful and reliable.

Currently its a simple Go server that scrapes tech news from various sources and it serves through a REST API. The goal is to create a simple and efficient way to get the latest tech news from multiple sources in one place.

It uses PostgreSQL to store sources, articles, sessions, and reader preferences, Python for a WordNet scoring pipeline, and Go for the server and fetching.

Feel free to contribute by opening issues or pull requests, but please be aware that this is a very early stage project and there are many things that need to be done before it can be considered stable or reliable.

Feed fetching accepts public HTTP/HTTPS destinations on their default ports.
The client validates saved URLs and redirects, checks all DNS answers, and
connects directly to validated IPs. Private, loopback, link-local, and selected
special-purpose ranges are blocked, including IPv4-mapped IPv6 addresses.
Environment proxies and HTTPS downgrade redirects are disabled. Each request
has an eight-second timeout and a 5 MiB limit on the decompressed response.
The conservative address policy in `internal/feed/http_client.go` should be
maintained against the [IANA IPv4](https://www.iana.org/assignments/iana-ipv4-special-registry/)
and [IPv6](https://www.iana.org/assignments/iana-ipv6-special-registry/) registries.

Rough roadmap:
- [ ] Add more sources
- [ ] Improve NLP scoring after some initial use

## Deployment (Docker / Railway)

The root `Dockerfile` builds one image containing the Go server, the built
frontend (served by the Go server from `FRONTEND_DIR`), Python, and the
Resnik/WordNet (NLTK) corpora downloaded at image build time, so no corpus
download or frontend build is needed at container start.

### Run with Docker

```sh
docker build -t pocket-news .
docker run --rm -p 6767:6767 -e DATABASE_URL='postgresql://USER:PASSWORD@HOST:5432/DB_NAME' pocket-news
```

`DATABASE_URL` must point at a PostgreSQL instance reachable from inside the
container. There is no separate migrate step: `database.Open` applies the
embedded schema migration and seed at startup.

Listen address behaviour:

- If `ADDR` is set (`host:port`), it takes precedence. This is the local-dev
  setup in `.env.example`: loopback `127.0.0.1:6767`, reached through nginx.
- Otherwise the server listens on `PORT`. Railway injects `PORT`
  automatically; the Docker image defaults `PORT` to `6767` for local runs.
  Leave `ADDR` unset on Railway/Docker so `PORT` is used.

Health check: `GET /healthz` (for example
`curl http://127.0.0.1:6767/healthz` against a locally mapped port).

Feed refresh is in-process, not a platform cron job: with
`FEED_REFRESH_CRON=true` (set in the Docker image) the server refreshes feeds
daily at 06:00 container time. Unset/false disables it.

### Deploy on Railway

1. Create a Railway project and add a PostgreSQL service.
2. Add an app service from this GitHub repository, using the Dockerfile
   builder (the root `Dockerfile`) — not a language/buildpack builder.
3. On the app service, set `DATABASE_URL` from the PostgreSQL service's
   internal reference variable (for example `${{ Postgres.DATABASE_URL }}`,
   adjusted to your PostgreSQL service name). Use the internal/private URL,
   not the public TCP URL. Leave `ADDR` unset.
4. Set the healthcheck path to `/healthz`.
5. Generate a domain for the app service (Networking → Generate Domain).
6. Set resource caps/limits on the services to bound usage.

Notes:

- No migrate step is needed: the server auto-applies the embedded migration
  and seed in `database.Open` at startup.
- Railway Free plan limits to be aware of: services sleep when idle, and
  there is no native cron or custom domain support. The daily refresh above
  runs in-process (gated by `FEED_REFRESH_CRON=true` in the image) while the
  container is up, so idle sleeping affects when it can run. Watch credit
  usage closely during the first week.
