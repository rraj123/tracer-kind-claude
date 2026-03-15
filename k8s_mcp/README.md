# k8s_mcp

Kubernetes API Reference MCP server. Implements the [Model Context Protocol](https://modelcontextprotocol.io/) over stdio (JSON-RPC 2.0) with no external dependencies beyond the Go standard library. Uses the Kubernetes OpenAPI spec for a given cluster version to answer questions about API groups, resource schemas, and deprecations.

Useful when developing operators or CRDs: query and understand resource schemas without digging through docs by hand.

## Prerequisites

- Go 1.21+ (or the version in `go.mod`).

## Build

Build places the binary in `bin/`:

```bash
make build
```

Output: `bin/k8s-mcp`.

## Run

The server runs over stdio. Typically it is started by an MCP client (e.g. Cursor), not interactively.

```bash
# Default K8s version (v1.30.0)
./bin/k8s-mcp

# Pin a specific OpenAPI spec version
K8S_VERSION=v1.29.0 ./bin/k8s-mcp
```

## Tools

| Tool | Description |
|------|-------------|
| **list_api_groups** | Enumerate Group/Version/Kind (GVK) triples. Filter by `kind_filter` or `group_filter`. |
| **lookup_k8s_resource** | Return the OpenAPI field schema for a resource. Args: `group`, `version`, `kind`; optional `include_nested` to expand refs. |
| **check_deprecations** | Scan a manifest YAML for removed or deprecated API versions/kinds. |

## Configuration

| Env | Description | Default |
|-----|-------------|---------|
| `K8S_VERSION` | Kubernetes version used to fetch the OpenAPI spec (e.g. `v1.30.0`). | `v1.30.0` |

## Cursor MCP

To use from Cursor, add an MCP server that runs this binary:

1. **Command:** Path to the built binary, e.g. `"/path/to/tracer-kind-claude/k8s_mcp/bin/k8s-mcp"`.
2. **Env (optional):** `K8S_VERSION=v1.30.0` (or your cluster version).
3. Restart/reconnect the MCP server after saving.

Then you can ask Cursor things like “What API versions exist for CronJob?” or “What fields does a Pod spec accept?” and it will use these tools against the Kubernetes API spec.

## Other targets

```bash
make clean   # remove bin/
make fmt     # go fmt
make vet     # go vet
```
