package common

import (
	"maps"
	"slices"
	"strings"
)

// OverrideLayer groups the body operations and static headers for one scope.
// Header operations share a destination with static headers of the same name.
type OverrideLayer struct {
	Body    map[string]any
	Headers map[string]any
}

// MergeOverrideLayers accepts scopes in increasing priority. Pick the owner
// of each destination before evaluating conditions, then run only the winning
// scope's operations in their original order. Keep unrelated destinations.
func MergeOverrideLayers(layers ...OverrideLayer) (map[string]any, map[string]any) {
	var single OverrideLayer
	count := 0
	for _, layer := range layers {
		if len(layer.Body)+len(layer.Headers) != 0 {
			single = layer
			count++
		}
	}
	headers := make(map[string]any)
	if count <= 1 {
		// A WebSocket keeps its handshake headers across attempts. Do not
		// retain an editable policy map or change the key casing on reuse.
		for _, name := range slices.Sorted(maps.Keys(single.Headers)) {
			headers[HeaderOverrideKey(name)] = single.Headers[name]
		}
		return single.Body, headers
	}

	owners := make(overrideOwners)
	operations := make([][]any, len(layers))
	var invalid map[string]any
	for i := len(layers) - 1; i >= 0; i-- {
		layer := layers[i]
		for _, name := range slices.Sorted(maps.Keys(layer.Headers)) {
			key := HeaderOverrideKey(name)
			if owners.claim(i, syncTarget{kind: "header", key: key}) {
				headers[key] = layer.Headers[name]
			}
		}
		raw, hasOperations := layer.Body["operations"]
		for _, name := range slices.Sorted(maps.Keys(layer.Body)) {
			if hasOperations && strings.EqualFold(strings.TrimSpace(name), "operations") {
				continue
			}
			path := escapeSjsonLiteralKey(name)
			if owners.claim(i, syncTarget{kind: "json", key: path}) {
				operations[i] = append(operations[i], map[string]any{"mode": "set", "path": path, "value": layer.Body[name]})
			}
		}
		if !hasOperations {
			continue
		}
		var ops []any
		switch typed := raw.(type) {
		case []any:
			ops = typed
		case []map[string]any:
			for _, op := range typed {
				ops = append(ops, op)
			}
		default:
			// Invalid channel operations must still fail in the relay parser.
			invalid = layer.Body
			continue
		}
		for _, value := range ops {
			if op, keep := owners.operation(i, value); keep {
				operations[i] = append(operations[i], op)
			}
		}
	}
	if invalid != nil {
		return invalid, headers
	}
	merged := slices.Concat(operations...)
	if len(merged) == 0 {
		return nil, headers
	}
	return map[string]any{"operations": merged}, headers
}

type overrideOwners map[syncTarget]int

// Moves and bidirectional sync are atomic. If either write conflicts with
// a higher layer, skip the operation without reserving its other destination.
func (owners overrideOwners) claim(layer int, targets ...syncTarget) bool {
	for _, target := range targets {
		if owners[target] > layer {
			return false
		}
	}
	for _, target := range targets {
		owners[target] = layer
	}
	return true
}

func (owners overrideOwners) operation(layer int, value any) (any, bool) {
	op, _ := value.(map[string]any)
	mode, _ := op["mode"].(string)
	path, _ := op["path"].(string)
	from, _ := op["from"].(string)
	to, _ := op["to"].(string)
	switch mode {
	case "copy":
		return value, owners.claim(layer, syncTarget{"json", to})
	case "move":
		return value, owners.claim(layer, syncTarget{"json", from}, syncTarget{"json", to})
	case "set_header", "delete_header":
		return value, owners.claim(layer, syncTarget{"header", HeaderOverrideKey(path)})
	case "copy_header", "move_header":
		if strings.TrimSpace(to) == "" {
			to = path
		}
		if strings.TrimSpace(from) == "" {
			from = path
		}
		target := syncTarget{"header", HeaderOverrideKey(to)}
		if mode == "move_header" {
			return value, owners.claim(layer, syncTarget{"header", HeaderOverrideKey(from)}, target)
		}
		return value, owners.claim(layer, target)
	case "pass_headers":
		names, err := parseHeaderPassThroughNames(op["value"])
		if err != nil {
			return value, true
		}
		kept := make([]string, 0, len(names))
		for _, name := range names {
			if owners.claim(layer, syncTarget{"header", HeaderOverrideKey(name)}) {
				kept = append(kept, name)
			}
		}
		if len(kept) == len(names) {
			return value, true
		}
		if len(kept) == 0 {
			return nil, false
		}
		filtered := maps.Clone(op)
		filtered["value"] = kept
		return filtered, true
	case "sync_fields":
		first, err := parseSyncTarget(from)
		second, otherErr := parseSyncTarget(to)
		if err != nil || otherErr != nil {
			return value, true
		}
		if first.kind == "header" {
			first.key = HeaderOverrideKey(first.key)
		}
		if second.kind == "header" {
			second.key = HeaderOverrideKey(second.key)
		}
		return value, owners.claim(layer, first, second)
	default:
		if isPathBasedOperation(mode) || isPolicyPathOperation(mode) {
			return value, owners.claim(layer, syncTarget{"json", path})
		}
		// Request guards (return_error) have no write target. Preserve them
		// and leave malformed operations to the existing validation path.
		return value, true
	}
}
