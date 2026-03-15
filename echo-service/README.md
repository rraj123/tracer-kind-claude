# echo-service

A minimal HTTP echo service. Returns the full request envelope as JSON — method,
path, headers, body, and an injected trace ID — with a server-side timestamp.

## Usage

```bash
make build
make run              # listens on :8080
make run-addr ADDR=:9191
```

Or directly:
```bash
./bin/echo-service -addr :8080
```

## Response shape

```json
{
  "trace_id": "b767429f-bc5c-4cc7-a5a4-da5999d122fd",
  "timestamp": "2026-03-10T14:32:01.123Z",
  "request": {
    "method": "POST",
    "path": "/echo",
    "headers": { "Content-Type": "application/json" },
    "body": "{\"msg\": \"hello\"}"
  }
}
```

## Notes

- If `X-Trace-Id` is present in the request, it is reflected back in the response
  body and as a response header.
- Designed to sit behind `tracer-proxy` but works standalone.
- To swap this service out, just point `tracer-proxy` at a different upstream.
