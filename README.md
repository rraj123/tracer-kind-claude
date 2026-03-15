# Projects

A **simple exercise to reverse-engineer and understand the parts** using minimal examples: a custom proxy (tracer-proxy), a simple echo service, a local Kubernetes cluster (kind-cluster), and an MCP server (k8s_mcp) that queries the Kubernetes API.

---

## Overview of the exercise

The exercise spans four parts:

1. **Echo service + tracer-proxy** — Validate the proxy against a simple echo service, then point it at `api.anthropic.com` to intercept and inspect real API traffic.
2. **kind-cluster** — Create a local Kubernetes cluster with a local registry (prereqs: Docker, Kind).
3. **k8s_mcp** — An MCP server that queries the Kubernetes API; useful when developing operators or CRDs to understand resource schemas.
4. **Cursor settings** — Configure Cursor to use the MCP server so the AI can look up API versions, fields, and deprecations.

---

## Part 1: Echo service and tracer-proxy

**tracer-proxy** is a reverse proxy that intercepts HTTP traffic and writes full request/response traces — headers, body, latency, and a correlation trace ID — to a structured NDJSON log file and coloured stdout.

### Step 1: Test the proxy with the echo service

The **echo service** (`echo-service/`) is a minimal HTTP service that returns the request envelope as JSON. Use it first to confirm the tracer-proxy works end-to-end without touching external APIs.

1. Run the echo service (from the `echo-service/` directory):
   ```bash
   cd echo-service && ./bin/echo-service -addr :8080
   ```
2. Run tracer-proxy with the echo service as upstream (from the `tracer-proxy/` directory):
   ```bash
   cd tracer-proxy
   make build
   ./bin/tracer-proxy -addr :9090 -upstream http://localhost:8080 -log-file ./trace.log
   ```
3. Send requests through the proxy (e.g. `curl http://localhost:9090/echo`) and inspect `trace.log` and stdout to see request/response traces.

### Step 2: Intercept real API traffic (e.g. Anthropic)

Once the proxy behaves correctly with the echo service, point it at **api.anthropic.com** to intercept and understand how real API calls look. You can do this in either of two ways:

- **Via flags (no code change):**
  ```bash
  ./bin/tracer-proxy -addr :9090 -upstream https://api.anthropic.com -log-file trace_anthropic.log
  ```
- **Via default in config** — In `tracer-proxy/config/config.go`, set the default upstream to `https://api.anthropic.com` (around lines 20–21) so that `make run` or `./bin/tracer-proxy` without `-upstream` uses it:
  ```go
  flag.StringVar(&c.Upstream, "upstream", envOr("PROXY_UPSTREAM", "https://api.anthropic.com"),
      "upstream service URL  [env: PROXY_UPSTREAM]")
  ```

Then send your API traffic through `http://localhost:9090` (with appropriate auth headers) and inspect the trace log to see request/response shape, headers, and latency.

You can achieve similar visibility with other proxies (e.g. **Envoy**, **mitmproxy**). Building your own proxy like tracer-proxy lets you **extend it for your own use cases** — custom logging, header injection, routing, or integration with your tooling.

---

## Part 2: kind-cluster

The **kind-cluster/** directory contains a script to create a local Kubernetes cluster with a local container registry.

**Prerequisites**

- **Docker** — running and available to your user.
- **Kind** — the `kind` binary ([install](https://kind.sigs.k8s.io/docs/user/quick-start/#installation)).

**Usage**

From the project root or the `kind-cluster/` directory:

```bash
cd kind-cluster
./setup-cluster.sh
```

This will:

- Start a local registry (if not already running).
- Create a Kind cluster (default name: `mcp-demo`) with the registry configured.
- Expose ports 80/443 for ingress-style workloads.

After it finishes, use `kubectl` with the new cluster and push images to the local registry as documented in the script output.

---

## Part 3: k8s_mcp

The **k8s_mcp/** directory implements an **MCP server** that talks to the Kubernetes API (using the OpenAPI spec for a given cluster version). It is useful when you are **developing your own operator or CRD** and want to query and understand resource schemas, API versions, and deprecations without digging through docs by hand.

**Tools provided (typical names):**

- **list_api_groups** — List Group/Version/Kind (GVK) triples; e.g. “What API versions exist for CronJob?”
- **lookup_k8s_resource** — Return the OpenAPI field schema for a given GVK (e.g. Deployment, Ingress, your CRD).
- **check_deprecations** — Scan a manifest YAML for removed or deprecated GVKs.

**Usage**

From the `k8s_mcp/` directory:

```bash
cd k8s_mcp
K8S_VERSION=v1.30.0 ./k8s-mcp
```

Run it as a subprocess (e.g. from Cursor via MCP config) so the IDE or AI can call these tools to answer questions about API versions, fields, and deprecations.

---

## Part 4: Cursor settings for the MCP server

To use the k8s_mcp server from Cursor (so the AI can query the Kubernetes API):

1. **MCP configuration** — In Cursor, open MCP or Cursor settings and add an MCP server entry that runs the `k8s_mcp` binary (often via a command like `path/to/k8s-mcp` or `path/to/k8s_mcp` with optional env such as `K8S_VERSION`).
2. **Server command** — Point the MCP config to the built binary, e.g.:
   - Command: path to the built executable in `k8s_mcp/` (e.g. `./k8s_mcp/k8s-mcp` from the projects root, or the absolute path to the binary).
   - Optional: set `K8S_VERSION` in the environment for that server (e.g. `v1.30.0`) to match your cluster or the version you care about.
3. **Restart / reconnect** — After saving, (re)start or reconnect the MCP server so Cursor picks up the tools.

Once configured, you can ask Cursor things like “What API versions are available for CronJob?” or “What fields does a PodDisruptionBudget spec accept?” and it will use the k8s_mcp tools to answer from the Kubernetes API spec.

---

## tracer-proxy reference

All commands below are from the `tracer-proxy/` directory unless noted.

### Usage

```bash
cd tracer-proxy
make build
make run                   # defaults: proxy :9090 → upstream (see config)

./bin/tracer-proxy \
  -addr      :9090 \
  -upstream  http://localhost:8080 \
  -log-file  ./trace.log
```

### Configuration

| Flag         | Env var          | Default (in code)       | Description                  |
|--------------|------------------|-------------------------|------------------------------|
| `-addr`      | `PROXY_ADDR`     | `:9090`                 | Proxy listen address         |
| `-upstream`  | `PROXY_UPSTREAM` | `https://api.anthropic.com` | Upstream service URL     |
| `-log-file`  | `LOG_FILE`       | `trace.log`             | NDJSON trace log path        |

### Trace log format (NDJSON)

One JSON object per line:

```json
{
  "trace_id":   "b767429f-bc5c-4cc7-a5a4-da5999d122fd",
  "timestamp":  "2026-03-10T14:32:01.123Z",
  "latency_ms": 4.71,
  "request": {
    "method":      "POST",
    "path":        "/echo",
    "remote_addr": "127.0.0.1:54321",
    "headers":     { "Content-Type": "application/json" },
    "body":        "{\"msg\": \"hello\"}"
  },
  "response": {
    "status":  200,
    "headers": { "Content-Type": "application/json" },
    "body":    "..."
  }
}
```

Query with `jq`:

```bash
tail -f tracer-proxy/trace.log | jq .
jq 'select(.response.status >= 400)' tracer-proxy/trace.log
jq '.latency_ms' tracer-proxy/trace.log | sort -n
```

---

## Summary

| Repo / part    | Purpose |
|----------------|--------|
| **echo-service/** | Simple HTTP echo service to test tracer-proxy. |
| **tracer-proxy/** | Custom proxy to trace HTTP; test with echo, then point at api.anthropic.com (or change default in `tracer-proxy/config/config.go`) to intercept and understand API traffic. Extend for your own use cases; alternatives include Envoy/mitmproxy. |
| **kind-cluster/** | Script to create a Kind cluster with local registry; prereqs: Docker, Kind. |
| **k8s_mcp/**     | MCP server that queries the Kubernetes API; useful for operator/CRD work and understanding schemas. |
| **Cursor MCP**   | Configure Cursor to run k8s_mcp so the AI can use list_api_groups, lookup_k8s_resource, check_deprecations. |

Together, this is a minimal setup to reverse-engineer and understand proxies, local Kubernetes, and Kubernetes API introspection via MCP.
