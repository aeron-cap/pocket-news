# Logging

Both binaries (`api` and `refresh`) log through `internal/logging`, which wraps `log/slog`.

## Output

- One JSON object per line on stdout. systemd sends it to journald, which handles storage and rotation, so the app never writes log files.
- Every line carries `service`, `version` (the git SHA, set at build time) and, when `APP_ENV` is set, `env`.
- Lines written with a request context also carry `request_id`, and `user_id` once the session is known.

| Variable | Values | Default |
|---|---|---|
| `LOG_LEVEL` | `debug`, `info`, `warn`, `error` | `info` |
| `LOG_FORMAT` | `json`, `text` | `json` |
| `APP_ENV` | any label, e.g. `production` | omitted |

An invalid `LOG_LEVEL` or `LOG_FORMAT` stops the binary at startup.

## Requests

- nginx sends `X-Request-ID` (its `$request_id`) with every API request. The API reuses it if it is 1 to 64 letters, digits, `-`, `_` or `.`, and generates a UUID otherwise. The ID is echoed in the `X-Request-ID` response header, so a user's bug report can be matched to the logs.
- Every request writes one `http request` line when it finishes, with `http.request.method`, `url.path`, `http.response.status_code`, `http.response.body.size` and `duration_ms`. It is `error` for 5xx, `debug` for `/healthz`, and `info` otherwise.
- A handler panic is logged as `panic recovered` with the panic value and stack, and the client gets a 500.
- The access line has `request_id` but not `user_id`, because the session is checked further in. Lines written by handlers have both, so filter on `request_id` to see a whole request.

```bash
journalctl -u pocket-news-api -o cat | jq 'select(.request_id == "<id from the X-Request-ID header>")'
```

## Writing log lines

- Use the `*Context` methods (`InfoContext`, `ErrorContext`, ...) whenever a context is in scope, so request values are attached.
- Messages are lowercase, static event names: `"feed refresh finished"`, not `"Finished refreshing 12 feeds"`. Anything variable goes in attributes.
- Attribute keys are snake_case. Errors always use the key `err`. Durations carry their unit: `duration_ms`.
- HTTP attributes follow OpenTelemetry semantic conventions: `http.request.method`, `url.path`, `http.response.status_code`, `http.response.body.size`.

## Levels

| Level | Use for |
|---|---|
| `error` | A server-side failure someone should look at: a 5xx response, a failed job run. |
| `warn` | Degraded but handled: one feed source failed, a session extension failed. |
| `info` | Lifecycle events and one access-log line per request. |
| `debug` | Diagnostics, including details of rejected client input (4xx). |

Client mistakes are not application errors. Logging them above `debug` lets any client flood the logs.

## Never log

- Session tokens, cookies, `Authorization` headers.
- `DATABASE_URL`, `PGPASSWORD` or any other secret.
- Request bodies or raw headers.
- Client IP addresses (nginx's access log keeps those).

Attributes with sensitive keys (`token`, `password`, `secret`, `cookie`, `authorization`, `database_url`, `pgpassword`, and keys ending in `_token`, `_password`, `_secret`) are redacted automatically. That is a safety net, not permission to log secrets.

## Reading logs in production

```bash
journalctl -u pocket-news-api -o cat | jq .
```

```bash
journalctl -u pocket-news-api -o cat | jq 'select(.level == "ERROR")'
```
