// Kubernetes API Reference MCP Server (Go)
//
// Implements the Model Context Protocol over stdio (JSON-RPC 2.0 framing)
// with zero external dependencies beyond the Go standard library.
//
// Tools:
//   - lookup_k8s_resource   — field schema for a GVK triple
//   - list_api_groups        — enumerate all GVK entries in the spec
//   - check_deprecations     — scan a manifest YAML for removed/deprecated GVKs
//
// Usage:
//
//	K8S_VERSION=v1.30.0 ./k8s-mcp
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
)

// ---------------------------------------------------------------------------
// MCP / JSON-RPC 2.0 wire types
// ---------------------------------------------------------------------------

type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id,omitempty"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// MCP initialize result
type initializeResult struct {
	ProtocolVersion string         `json:"protocolVersion"`
	Capabilities    map[string]any `json:"capabilities"`
	ServerInfo      serverInfo     `json:"serverInfo"`
}

type serverInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// MCP tool list result
type toolsListResult struct {
	Tools []toolDef `json:"tools"`
}

type toolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// MCP tool call result
type toolCallResult struct {
	Content []contentBlock `json:"content"`
	IsError bool           `json:"isError,omitempty"`
}

type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// ---------------------------------------------------------------------------
// Kubernetes OpenAPI spec cache
// ---------------------------------------------------------------------------

var (
	specOnce   sync.Once
	cachedSpec map[string]any
	specErr    error
)

func k8sVersion() string {
	if v := os.Getenv("K8S_VERSION"); v != "" {
		return v
	}
	return "v1.30.0"
}

func swaggerURL() string {
	if u := os.Getenv("K8S_SWAGGER_URL"); u != "" {
		return u
	}
	return fmt.Sprintf(
		"https://raw.githubusercontent.com/kubernetes/kubernetes/refs/heads/master/api/openapi-spec/swagger.json",
		k8sVersion(),
	)
}

func loadSpec() (map[string]any, error) {
	specOnce.Do(func() {
		url := swaggerURL()
		log.Printf("[k8s-mcp] fetching spec from %s", url)

		resp, err := http.Get(url) //nolint:gosec
		if err != nil {
			specErr = fmt.Errorf("HTTP GET failed: %w", err)
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			specErr = fmt.Errorf("unexpected status %d", resp.StatusCode)
			return
		}

		var spec map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&spec); err != nil {
			specErr = fmt.Errorf("JSON decode failed: %w", err)
			return
		}

		cachedSpec = spec
		defs, _ := spec["definitions"].(map[string]any)
		log.Printf("[k8s-mcp] spec loaded — %d definitions", len(defs))
	})
	return cachedSpec, specErr
}

// ---------------------------------------------------------------------------
// Spec helpers
// ---------------------------------------------------------------------------

func definitions(spec map[string]any) map[string]any {
	defs, _ := spec["definitions"].(map[string]any)
	return defs
}

// gvkList returns the x-kubernetes-group-version-kind list from a definition.
func gvkList(def map[string]any) []map[string]string {
	raw, ok := def["x-kubernetes-group-version-kind"]
	if !ok {
		return nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]string, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		entry := map[string]string{
			"group":   strVal(m, "group"),
			"version": strVal(m, "version"),
			"kind":    strVal(m, "kind"),
		}
		out = append(out, entry)
	}
	return out
}

func strVal(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// resolveRef strips the #/definitions/ prefix.
func resolveRef(ref string) string {
	return strings.TrimPrefix(ref, "#/definitions/")
}

// normaliseGroup maps "core" / "" → "" for comparison.
func normaliseGroup(g string) string {
	if strings.ToLower(g) == "core" {
		return ""
	}
	return g
}

// summariseProperty converts a swagger property map to a concise dict.
func summariseProperty(name string, prop map[string]any, required map[string]bool) map[string]any {
	summary := map[string]any{
		"name":     name,
		"required": required[name],
	}

	if ref, ok := prop["$ref"].(string); ok {
		summary["type"] = "$ref"
		summary["ref"] = resolveRef(ref)
	} else if typ, _ := prop["type"].(string); typ == "array" {
		if items, ok := prop["items"].(map[string]any); ok {
			if ref, ok := items["$ref"].(string); ok {
				summary["type"] = "array<" + resolveRef(ref) + ">"
			} else {
				summary["type"] = "array<" + strVal(items, "type") + ">"
			}
		}
	} else if typ != "" {
		summary["type"] = typ
		if fmt, _ := prop["format"].(string); fmt != "" {
			summary["format"] = fmt
		}
	} else {
		summary["type"] = "object"
	}

	if desc, _ := prop["description"].(string); desc != "" {
		summary["description"] = truncate(desc, 300)
		summary["deprecated"] = strings.Contains(strings.ToLower(desc), "deprecated")
	}

	return summary
}

// requiredSet builds a set from the "required" array of a definition.
func requiredSet(def map[string]any) map[string]bool {
	req := map[string]bool{}
	if arr, ok := def["required"].([]any); ok {
		for _, v := range arr {
			if s, ok := v.(string); ok {
				req[s] = true
			}
		}
	}
	return req
}

// ---------------------------------------------------------------------------
// Known hard GVK deprecations / removals
// ---------------------------------------------------------------------------

type gvkDeprecation struct {
	Group      string
	Version    string
	Kind       string
	RemovedIn  string
	UseInstead string
}

var knownDeprecations = []gvkDeprecation{
	// 1.16
	{"extensions", "v1beta1", "Deployment", "1.16", "apps/v1 Deployment"},
	{"extensions", "v1beta1", "DaemonSet", "1.16", "apps/v1 DaemonSet"},
	{"extensions", "v1beta1", "ReplicaSet", "1.16", "apps/v1 ReplicaSet"},
	{"extensions", "v1beta1", "StatefulSet", "1.16", "apps/v1 StatefulSet"},
	{"extensions", "v1beta1", "Ingress", "1.20", "networking.k8s.io/v1 Ingress"},
	// 1.22
	{"admissionregistration.k8s.io", "v1beta1", "MutatingWebhookConfiguration", "1.22", "admissionregistration.k8s.io/v1"},
	{"admissionregistration.k8s.io", "v1beta1", "ValidatingWebhookConfiguration", "1.22", "admissionregistration.k8s.io/v1"},
	{"apiextensions.k8s.io", "v1beta1", "CustomResourceDefinition", "1.22", "apiextensions.k8s.io/v1"},
	{"rbac.authorization.k8s.io", "v1beta1", "ClusterRole", "1.22", "rbac.authorization.k8s.io/v1"},
	{"rbac.authorization.k8s.io", "v1beta1", "ClusterRoleBinding", "1.22", "rbac.authorization.k8s.io/v1"},
	{"rbac.authorization.k8s.io", "v1beta1", "Role", "1.22", "rbac.authorization.k8s.io/v1"},
	{"rbac.authorization.k8s.io", "v1beta1", "RoleBinding", "1.22", "rbac.authorization.k8s.io/v1"},
	// 1.25
	{"batch", "v1beta1", "CronJob", "1.25", "batch/v1 CronJob"},
	{"policy", "v1beta1", "PodDisruptionBudget", "1.25", "policy/v1 PodDisruptionBudget"},
	{"policy", "v1beta1", "PodSecurityPolicy", "1.25", "Removed — migrate to Pod Security Admission"},
	// 1.29
	{"flowcontrol.apiserver.k8s.io", "v1beta2", "FlowSchema", "1.29", "flowcontrol.apiserver.k8s.io/v1"},
	{"flowcontrol.apiserver.k8s.io", "v1beta2", "PriorityLevelConfiguration", "1.29", "flowcontrol.apiserver.k8s.io/v1"},
}

// ---------------------------------------------------------------------------
// Tool: lookup_k8s_resource
// ---------------------------------------------------------------------------

type lookupArgs struct {
	Group         string `json:"group"`
	Version       string `json:"version"`
	Kind          string `json:"kind"`
	IncludeNested bool   `json:"include_nested"`
}

func toolLookupK8sResource(rawArgs json.RawMessage) (any, error) {
	var args lookupArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid args: %w", err)
	}

	spec, err := loadSpec()
	if err != nil {
		return nil, fmt.Errorf("spec unavailable: %w", err)
	}

	defs := definitions(spec)
	normGroup := normaliseGroup(args.Group)

	var matchedKey string
	var matchedDef map[string]any

	for key, raw := range defs {
		def, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		for _, gvk := range gvkList(def) {
			if strings.EqualFold(gvk["kind"], args.Kind) &&
				strings.EqualFold(gvk["version"], args.Version) &&
				strings.EqualFold(gvk["group"], normGroup) {
				matchedKey = key
				matchedDef = def
				break
			}
		}
		if matchedKey != "" {
			break
		}
	}

	if matchedDef == nil {
		return map[string]any{
			"error": fmt.Sprintf("no definition found for %s/%s/%s", args.Group, args.Version, args.Kind),
			"hint":  "try list_api_groups with kind_filter to discover valid GVKs",
		}, nil
	}

	req := requiredSet(matchedDef)
	props, _ := matchedDef["properties"].(map[string]any)

	properties := make([]map[string]any, 0, len(props))
	for name, raw := range props {
		if prop, ok := raw.(map[string]any); ok {
			properties = append(properties, summariseProperty(name, prop, req))
		}
	}
	sort.Slice(properties, func(i, j int) bool {
		return properties[i]["name"].(string) < properties[j]["name"].(string)
	})

	requiredList := make([]string, 0, len(req))
	for k := range req {
		requiredList = append(requiredList, k)
	}
	sort.Strings(requiredList)

	result := map[string]any{
		"gvk": map[string]string{
			"group":   normGroup,
			"version": args.Version,
			"kind":    args.Kind,
		},
		"definition_key": matchedKey,
		"description":    truncate(strVal(matchedDef, "description"), 500),
		"required":       requiredList,
		"properties":     properties,
	}

	if args.IncludeNested {
		nested := map[string]any{}
		for _, p := range properties {
			ref, _ := p["ref"].(string)
			if ref == "" {
				// extract from array<Foo> type
				t, _ := p["type"].(string)
				if strings.HasPrefix(t, "array<") && strings.HasSuffix(t, ">") {
					ref = t[6 : len(t)-1]
				}
			}
			if ref == "" {
				continue
			}
			raw, ok := defs[ref]
			if !ok {
				continue
			}
			sub, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			subReq := requiredSet(sub)
			subProps, _ := sub["properties"].(map[string]any)
			subProperties := make([]map[string]any, 0, len(subProps))
			for name, raw := range subProps {
				if prop, ok := raw.(map[string]any); ok {
					subProperties = append(subProperties, summariseProperty(name, prop, subReq))
				}
			}
			sort.Slice(subProperties, func(i, j int) bool {
				return subProperties[i]["name"].(string) < subProperties[j]["name"].(string)
			})
			nested[ref] = map[string]any{
				"description": truncate(strVal(sub, "description"), 300),
				"properties":  subProperties,
			}
		}
		result["nested"] = nested
	}

	return result, nil
}

// ---------------------------------------------------------------------------
// Tool: list_api_groups
// ---------------------------------------------------------------------------

type listArgs struct {
	KindFilter              string `json:"kind_filter"`
	GroupFilter             string `json:"group_filter"`
	IncludeDeprecatedFields bool   `json:"include_deprecated_fields"`
}

func toolListAPIGroups(rawArgs json.RawMessage) (any, error) {
	var args listArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid args: %w", err)
	}

	spec, err := loadSpec()
	if err != nil {
		return nil, fmt.Errorf("spec unavailable: %w", err)
	}

	defs := definitions(spec)
	type entry struct {
		Group      string `json:"group"`
		Version    string `json:"version"`
		Kind       string `json:"kind"`
		APIVersion string `json:"api_version"`
		Deprecated string `json:"deprecated,omitempty"`
	}

	seen := map[string]bool{}
	var entries []entry

	for _, raw := range defs {
		def, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		for _, gvk := range gvkList(def) {
			g := gvk["group"]
			if g == "" {
				g = "core"
			}
			v := gvk["version"]
			k := gvk["kind"]

			if args.KindFilter != "" && !strings.Contains(strings.ToLower(k), strings.ToLower(args.KindFilter)) {
				continue
			}
			if args.GroupFilter != "" && !strings.Contains(strings.ToLower(g), strings.ToLower(args.GroupFilter)) {
				continue
			}

			key := g + "/" + v + "/" + k
			if seen[key] {
				continue
			}
			seen[key] = true

			apiVersion := v
			if g != "core" {
				apiVersion = g + "/" + v
			}

			e := entry{Group: g, Version: v, Kind: k, APIVersion: apiVersion}
			if args.IncludeDeprecatedFields {
				desc := strVal(def, "description")
				if strings.Contains(strings.ToLower(desc), "deprecated") {
					e.Deprecated = "true"
				} else {
					e.Deprecated = "false"
				}
			}
			entries = append(entries, e)
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Group != entries[j].Group {
			return entries[i].Group < entries[j].Group
		}
		if entries[i].Version != entries[j].Version {
			return entries[i].Version < entries[j].Version
		}
		return entries[i].Kind < entries[j].Kind
	})

	return map[string]any{
		"k8s_version": k8sVersion(),
		"total":       len(entries),
		"entries":     entries,
	}, nil
}

// ---------------------------------------------------------------------------
// Tool: check_deprecations
// ---------------------------------------------------------------------------

type checkArgs struct {
	ManifestYAML string `json:"manifest_yaml"`
}

// parseAPIVersion splits "apps/v1" → ("apps","v1"), "v1" → ("","v1").
func parseAPIVersion(apiVersion string) (group, version string) {
	if idx := strings.Index(apiVersion, "/"); idx != -1 {
		return apiVersion[:idx], apiVersion[idx+1:]
	}
	return "", apiVersion
}

// extractManifestFields performs a minimal YAML parse for top-level string
// fields and nested metadata.name. Handles all standard Kubernetes manifests
// without requiring an external YAML library.
func extractManifestFields(doc string) (apiVersion, kind, name string) {
	inMetadata := false
	for _, rawLine := range strings.Split(doc, "\n") {
		line := strings.TrimRight(rawLine, " \t\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// Detect metadata block (no leading whitespace, key is "metadata")
		if line == "metadata:" || strings.HasPrefix(line, "metadata:") {
			inMetadata = true
			continue
		}
		// Leave metadata block when we hit another top-level key
		if inMetadata && len(line) > 0 && line[0] != ' ' && line[0] != '\t' {
			inMetadata = false
		}

		if kv := splitKV(line); kv != nil {
			k, v := kv[0], kv[1]
			stripped := strings.TrimSpace(k)
			val := strings.TrimSpace(v)
			val = strings.Trim(val, `"'`)

			if inMetadata && stripped == "name" {
				name = val
			} else if !inMetadata {
				switch stripped {
				case "apiVersion":
					apiVersion = val
				case "kind":
					kind = val
				}
			}
		}
	}
	return
}

// splitKV splits "  key: value" into ["  key", "value"], or nil if no colon.
func splitKV(line string) []string {
	idx := strings.Index(line, ":")
	if idx == -1 {
		return nil
	}
	return []string{line[:idx], line[idx+1:]}
}

func toolCheckDeprecations(rawArgs json.RawMessage) (any, error) {
	var args checkArgs
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return nil, fmt.Errorf("invalid args: %w", err)
	}

	// Split multi-document YAML on "---"
	docs := splitYAMLDocs(args.ManifestYAML)
	if len(docs) == 0 {
		return map[string]any{"error": "no valid YAML documents found in input"}, nil
	}

	spec, err := loadSpec()
	if err != nil {
		return nil, fmt.Errorf("spec unavailable: %w", err)
	}
	defs := definitions(spec)

	type deprecatedField struct {
		Field       string `json:"field"`
		Description string `json:"description"`
	}
	type resourceReport struct {
		Name             string            `json:"name"`
		GVK              map[string]string `json:"gvk"`
		GVKStatus        string            `json:"gvk_status"`
		GVKRemovedIn     string            `json:"gvk_removed_in,omitempty"`
		GVKUseInstead    string            `json:"gvk_use_instead,omitempty"`
		Hint             string            `json:"hint,omitempty"`
		DeprecatedFields []deprecatedField `json:"deprecated_fields"`
	}

	var resources []resourceReport
	nErrors, nWarnings, nClean := 0, 0, 0

	for _, doc := range docs {
		apiVersion, kind, name := extractManifestFields(doc)
		if apiVersion == "" && kind == "" {
			continue
		}

		group, version := parseAPIVersion(apiVersion)
		normGroup := normaliseGroup(group)

		report := resourceReport{
			Name:             name,
			GVK:              map[string]string{"group": group, "version": version, "kind": kind},
			GVKStatus:        "ok",
			DeprecatedFields: []deprecatedField{},
		}

		// 1. GVK-level deprecation check
		for _, dep := range knownDeprecations {
			if strings.EqualFold(dep.Kind, kind) &&
				strings.EqualFold(dep.Version, version) &&
				strings.EqualFold(dep.Group, normGroup) {
				report.GVKStatus = "removed"
				report.GVKRemovedIn = dep.RemovedIn
				report.GVKUseInstead = dep.UseInstead
				nErrors++
				break
			}
		}

		// 2. Field-level check via OpenAPI spec
		var matchedDef map[string]any
		for _, raw := range defs {
			def, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			for _, gvk := range gvkList(def) {
				if strings.EqualFold(gvk["kind"], kind) &&
					strings.EqualFold(gvk["version"], version) &&
					strings.EqualFold(gvk["group"], normGroup) {
					matchedDef = def
					break
				}
			}
			if matchedDef != nil {
				break
			}
		}

		if matchedDef != nil {
			props, _ := matchedDef["properties"].(map[string]any)
			for fieldName, raw := range props {
				prop, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				desc := strVal(prop, "description")
				if strings.Contains(strings.ToLower(desc), "deprecated") {
					report.DeprecatedFields = append(report.DeprecatedFields, deprecatedField{
						Field:       fieldName,
						Description: truncate(desc, 200),
					})
				}
			}
			if len(report.DeprecatedFields) > 0 && report.GVKStatus == "ok" {
				report.GVKStatus = "has_deprecated_fields"
				nWarnings++
			} else if report.GVKStatus == "ok" {
				nClean++
			}
		} else if report.GVKStatus == "ok" {
			report.GVKStatus = "schema_not_found"
			report.Hint = fmt.Sprintf(
				"%s/%s not found in %s spec — may be a CRD or unknown apiVersion",
				apiVersion, kind, k8sVersion(),
			)
			nWarnings++
		}

		resources = append(resources, report)
	}

	return map[string]any{
		"summary": map[string]int{
			"total":    len(resources),
			"errors":   nErrors,
			"warnings": nWarnings,
			"clean":    nClean,
		},
		"resources": resources,
	}, nil
}

// splitYAMLDocs splits a multi-document YAML string on "---" lines.
func splitYAMLDocs(input string) []string {
	var docs []string
	var current strings.Builder
	for _, line := range strings.Split(input, "\n") {
		if strings.TrimSpace(line) == "---" {
			if s := strings.TrimSpace(current.String()); s != "" {
				docs = append(docs, s)
			}
			current.Reset()
		} else {
			current.WriteString(line)
			current.WriteByte('\n')
		}
	}
	if s := strings.TrimSpace(current.String()); s != "" {
		docs = append(docs, s)
	}
	return docs
}

// ---------------------------------------------------------------------------
// Tool registry
// ---------------------------------------------------------------------------

var tools = toolsListResult{
	Tools: []toolDef{
		{
			Name: "lookup_k8s_resource",
			Description: `Return the OpenAPI field schema for a Kubernetes resource identified by
its Group / Version / Kind (GVK) triple.

Parameters:
  group          - API group: "apps", "networking.k8s.io", "batch".
                   Use "core" or "" for core resources (Pod, Service…).
  version        - API version: "v1", "v1beta1", "v2".
  kind           - Resource kind (PascalCase): "Deployment", "Ingress", "CronJob".
  include_nested - When true, expands first-level $ref sub-objects inline.

Returns field list with name, type, required, description, and deprecated flag.

Example prompts:
  "What fields does a PodDisruptionBudget spec accept in policy/v1?"
  "Show me the Ingress schema for networking.k8s.io/v1"
  "What does HorizontalPodAutoscaler status look like?"`,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"group":          map[string]any{"type": "string", "description": "API group (use 'core' for core resources)"},
					"version":        map[string]any{"type": "string", "description": "API version, e.g. v1 or v1beta1"},
					"kind":           map[string]any{"type": "string", "description": "Resource kind in PascalCase"},
					"include_nested": map[string]any{"type": "boolean", "description": "Expand $ref sub-schemas one level deep"},
				},
				"required": []string{"group", "version", "kind"},
			},
		},
		{
			Name: "list_api_groups",
			Description: `Enumerate all Group / Version / Kind triples present in the Kubernetes
OpenAPI spec for the configured cluster version.

Use to:
  - Find which apiVersions exist for a given kind (e.g. "CronJob").
  - Browse all resources within a group (e.g. "networking.k8s.io").
  - Discover the correct apiVersion string to use in a manifest.

Parameters:
  kind_filter               - Case-insensitive substring filter on kind.
  group_filter              - Case-insensitive substring filter on group.
  include_deprecated_fields - Add a 'deprecated' column to results.

Example prompts:
  "What API groups exist for NetworkPolicy?"
  "List all resources in the policy group"
  "What version should I use for HorizontalPodAutoscaler?"`,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"kind_filter":               map[string]any{"type": "string", "description": "Substring filter on kind name"},
					"group_filter":              map[string]any{"type": "string", "description": "Substring filter on group name"},
					"include_deprecated_fields": map[string]any{"type": "boolean", "description": "Flag definitions marked deprecated"},
				},
			},
		},
		{
			Name: "check_deprecations",
			Description: `Parse one or more Kubernetes manifests (YAML, multi-document with --- separators)
and return a deprecation report.

Checks:
  1. GVK-level removals — known removed apiVersions (extensions/v1beta1,
     policy/v1beta1 PodSecurityPolicy, etc.) with the Kubernetes version
     they were removed in and the recommended replacement.
  2. Field-level deprecations — fields in the OpenAPI spec whose description
     contains "deprecated", listed per resource.

Parameter:
  manifest_yaml - Raw YAML string, multi-document supported.

Example prompts:
  "Check this Deployment manifest for deprecated API versions" (paste YAML)
  "Does my Helm output use any removed apiVersions?"
  "Flag anything deprecated before I apply this manifest"`,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"manifest_yaml": map[string]any{
						"type":        "string",
						"description": "Raw Kubernetes manifest YAML (multi-document supported)",
					},
				},
				"required": []string{"manifest_yaml"},
			},
		},
	},
}

// ---------------------------------------------------------------------------
// MCP dispatcher
// ---------------------------------------------------------------------------

func dispatch(req jsonRPCRequest) jsonRPCResponse {
	base := jsonRPCResponse{JSONRPC: "2.0", ID: req.ID}

	switch req.Method {
	case "initialize":
		base.Result = initializeResult{
			ProtocolVersion: "2024-11-05",
			Capabilities:    map[string]any{"tools": map[string]any{}},
			ServerInfo:      serverInfo{Name: "k8s-api-ref", Version: "1.0.0"},
		}

	case "notifications/initialized":
		// No response needed for notifications.
		return jsonRPCResponse{}

	case "tools/list":
		base.Result = tools

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			base.Error = &rpcError{Code: -32602, Message: "invalid params: " + err.Error()}
			return base
		}

		var (
			result any
			err    error
		)
		switch params.Name {
		case "lookup_k8s_resource":
			result, err = toolLookupK8sResource(params.Arguments)
		case "list_api_groups":
			result, err = toolListAPIGroups(params.Arguments)
		case "check_deprecations":
			result, err = toolCheckDeprecations(params.Arguments)
		default:
			base.Error = &rpcError{Code: -32601, Message: "unknown tool: " + params.Name}
			return base
		}

		if err != nil {
			encoded, _ := json.Marshal(map[string]string{"error": err.Error()})
			base.Result = toolCallResult{
				Content: []contentBlock{{Type: "text", Text: string(encoded)}},
				IsError: true,
			}
			return base
		}

		encoded, _ := json.MarshalIndent(result, "", "  ")
		base.Result = toolCallResult{
			Content: []contentBlock{{Type: "text", Text: string(encoded)}},
		}

	default:
		base.Error = &rpcError{Code: -32601, Message: "method not found: " + req.Method}
	}

	return base
}

// ---------------------------------------------------------------------------
// Main — stdio transport (newline-delimited JSON-RPC)
// ---------------------------------------------------------------------------

func main() {
	log.SetOutput(os.Stderr)
	log.SetFlags(log.Ltime)
	log.Printf("[k8s-mcp] starting — K8S_VERSION=%s", k8sVersion())

	reader := bufio.NewReader(os.Stdin)
	writer := bufio.NewWriter(os.Stdout)

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			if err == io.EOF {
				break
			}
			log.Printf("[k8s-mcp] read error: %v", err)
			break
		}

		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		var req jsonRPCRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			log.Printf("[k8s-mcp] parse error: %v", err)
			continue
		}

		resp := dispatch(req)

		// Notifications produce an empty response — skip writing.
		if resp.JSONRPC == "" {
			continue
		}

		out, _ := json.Marshal(resp)
		_, _ = fmt.Fprintf(writer, "%s\n", out)
		_ = writer.Flush()
	}
}
