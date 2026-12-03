package daemon

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/multica-ai/multica/server/internal/projectorchestration"
)

// mergeCanonicalDocumentSections applies local and platform changes to
// disjoint canonical Markdown sections. Frontmatter is platform-owned and
// always comes from the new document. A same-section edit, metadata edit,
// malformed document, or unsupported path remains a conflict.
func mergeCanonicalDocumentSections(path, base, local, platform string) (string, bool) {
	if path == projectorchestration.CanonicalTasksPath {
		return mergeCanonicalTasks(base, local, platform)
	}
	if path != projectorchestration.CanonicalPRDPath && path != projectorchestration.CanonicalArchitecturePath {
		return "", false
	}
	baseHeader, baseBody, ok := splitCanonicalDocument(base)
	if !ok {
		return "", false
	}
	localHeader, localBody, ok := splitCanonicalDocument(local)
	if !ok || localHeader != baseHeader {
		return "", false
	}
	platformHeader, platformBody, ok := splitCanonicalDocument(platform)
	if !ok {
		return "", false
	}
	baseSections, baseOrder, ok := splitCanonicalSections(baseBody)
	if !ok {
		return "", false
	}
	localSections, localOrder, ok := splitCanonicalSections(localBody)
	if !ok || !sameSectionOrder(baseOrder, localOrder) {
		return "", false
	}
	platformSections, platformOrder, ok := splitCanonicalSections(platformBody)
	if !ok || !sameSectionOrder(baseOrder, platformOrder) {
		return "", false
	}

	merged := make([]string, 0, len(baseOrder))
	for _, section := range baseOrder {
		baseText := baseSections[section]
		localText := localSections[section]
		platformText := platformSections[section]
		switch {
		case localText == baseText:
			merged = append(merged, platformText)
		case platformText == baseText || localText == platformText:
			merged = append(merged, localText)
		default:
			return "", false
		}
	}
	return platformHeader + strings.Join(merged, ""), true
}

type canonicalTasks struct {
	header    string
	goal      string
	nodes     map[string]projectorchestration.NodeSpec
	order     []string
	edges     []projectorchestration.EdgeSpec
	completed map[string]bool
}

func mergeCanonicalTasks(base, local, platform string) (string, bool) {
	b, ok := parseCanonicalTasks(base)
	if !ok {
		return "", false
	}
	l, ok := parseCanonicalTasks(local)
	if !ok || l.header != b.header {
		return "", false
	}
	p, ok := parseCanonicalTasks(platform)
	if !ok {
		return "", false
	}
	if !sameExistingNodeOrder(b.order, l.order, b.nodes) {
		return "", false
	}
	for key, baseCompleted := range b.completed {
		if l.completed[key] != baseCompleted {
			return "", false
		}
	}
	for key, completed := range l.completed {
		if _, existed := b.completed[key]; !existed && completed {
			return "", false
		}
	}

	goal, ok := mergeText(b.goal, l.goal, p.goal)
	if !ok {
		return "", false
	}
	edges, ok := mergeEdges(b.edges, l.edges, p.edges)
	if !ok {
		return "", false
	}

	mergedNodes := make(map[string]projectorchestration.NodeSpec, len(b.nodes)+len(l.nodes)+len(p.nodes))
	order := append([]string(nil), p.order...)
	seen := make(map[string]bool, len(order))
	for _, key := range order {
		seen[key] = true
	}
	for _, key := range l.order {
		if !seen[key] {
			order = append(order, key)
			seen[key] = true
		}
	}
	keys := make(map[string]bool)
	for key := range b.nodes {
		keys[key] = true
	}
	for key := range l.nodes {
		keys[key] = true
	}
	for key := range p.nodes {
		keys[key] = true
	}
	for key := range keys {
		bn, bok := b.nodes[key]
		ln, lok := l.nodes[key]
		pn, pok := p.nodes[key]
		switch {
		case !bok:
			if lok && pok {
				if reflect.DeepEqual(ln, pn) {
					mergedNodes[key] = pn
				} else {
					return "", false
				}
			} else if lok {
				mergedNodes[key] = ln
			} else if pok {
				mergedNodes[key] = pn
			}
		case !lok:
			if !pok {
				continue
			}
			if reflect.DeepEqual(pn, bn) {
				continue
			}
			return "", false // local deletion conflicts with a platform edit
		case !pok:
			if reflect.DeepEqual(ln, bn) {
				continue
			}
			return "", false // platform deletion conflicts with a local edit
		default:
			merged, ok := mergeNodeSpec(bn, ln, pn)
			if !ok {
				return "", false
			}
			mergedNodes[key] = merged
		}
	}

	var out strings.Builder
	out.WriteString(p.header)
	fmt.Fprintf(&out, "# %s\n\n## Tasks\n", goal)
	for _, key := range order {
		node, exists := mergedNodes[key]
		if !exists {
			continue
		}
		raw, err := json.Marshal(node)
		if err != nil {
			return "", false
		}
		// Execution state is platform-owned. Preserve the current platform
		// marker even when the node's editable fields were merged locally.
		marker := " "
		if platformNodeCompleted(p, key) {
			marker = "x"
		}
		fmt.Fprintf(&out, "- [%s] %s\n", marker, raw)
	}
	out.WriteString("\n## Dependencies\n")
	for _, edge := range edges {
		raw, err := json.Marshal(edge)
		if err != nil {
			return "", false
		}
		fmt.Fprintf(&out, "- %s\n", raw)
	}
	return out.String(), true
}

func platformNodeCompleted(tasks canonicalTasks, key string) bool {
	// The parser retains canonical node data; execution markers are represented
	// separately in order to prevent local checkbox edits from changing state.
	return tasks.completed[key]
}

func parseCanonicalTasks(content string) (canonicalTasks, bool) {
	header, body, ok := splitCanonicalDocument(content)
	if !ok {
		return canonicalTasks{}, false
	}
	lines := strings.Split(body, "\n")
	if len(lines) < 5 || !strings.HasPrefix(lines[0], "# ") {
		return canonicalTasks{}, false
	}
	goal := strings.TrimPrefix(lines[0], "# ")
	var decodedGoal string
	if err := json.Unmarshal([]byte(goal), &decodedGoal); err != nil {
		return canonicalTasks{}, false
	}
	canonicalGoal, err := json.Marshal(decodedGoal)
	if err != nil || string(canonicalGoal) != goal {
		return canonicalTasks{}, false
	}
	if lines[1] != "" || lines[2] != "## Tasks" {
		return canonicalTasks{}, false
	}
	result := canonicalTasks{header: header, goal: goal, nodes: map[string]projectorchestration.NodeSpec{}, completed: map[string]bool{}}
	idx := 3
	for idx < len(lines) && lines[idx] != "" {
		line := lines[idx]
		completed := false
		var raw string
		switch {
		case strings.HasPrefix(line, "- [ ] "):
			raw = strings.TrimPrefix(line, "- [ ] ")
		case strings.HasPrefix(line, "- [x] "):
			completed = true
			raw = strings.TrimPrefix(line, "- [x] ")
		default:
			return canonicalTasks{}, false
		}
		var node projectorchestration.NodeSpec
		if err := json.Unmarshal([]byte(raw), &node); err != nil || node.Key == "" {
			return canonicalTasks{}, false
		}
		canonical, err := json.Marshal(node)
		if err != nil || string(canonical) != raw {
			return canonicalTasks{}, false
		}
		if _, exists := result.nodes[node.Key]; exists {
			return canonicalTasks{}, false
		}
		result.nodes[node.Key] = node
		result.order = append(result.order, node.Key)
		result.completed[node.Key] = completed
		idx++
	}
	if idx >= len(lines) || lines[idx] != "" || idx+1 >= len(lines) || lines[idx+1] != "## Dependencies" {
		return canonicalTasks{}, false
	}
	idx += 2
	for ; idx < len(lines); idx++ {
		if lines[idx] == "" {
			continue
		}
		if !strings.HasPrefix(lines[idx], "- ") {
			return canonicalTasks{}, false
		}
		raw := strings.TrimPrefix(lines[idx], "- ")
		var edge projectorchestration.EdgeSpec
		if err := json.Unmarshal([]byte(raw), &edge); err != nil {
			return canonicalTasks{}, false
		}
		canonical, err := json.Marshal(edge)
		if err != nil || string(canonical) != raw {
			return canonicalTasks{}, false
		}
		result.edges = append(result.edges, edge)
	}
	return result, true
}

func mergeText(base, local, platform string) (string, bool) {
	switch {
	case local == base:
		return platform, true
	case platform == base || local == platform:
		return local, true
	default:
		return "", false
	}
}

func mergeEdges(base, local, platform []projectorchestration.EdgeSpec) ([]projectorchestration.EdgeSpec, bool) {
	bm, _, ok := edgeMap(base)
	if !ok {
		return nil, false
	}
	lm, lo, ok := edgeMap(local)
	if !ok {
		return nil, false
	}
	pm, po, ok := edgeMap(platform)
	if !ok {
		return nil, false
	}
	order := append([]string(nil), po...)
	seen := map[string]bool{}
	for _, key := range order {
		seen[key] = true
	}
	for _, key := range lo {
		if !seen[key] {
			order = append(order, key)
			seen[key] = true
		}
	}
	keys := map[string]bool{}
	for key := range bm {
		keys[key] = true
	}
	for key := range lm {
		keys[key] = true
	}
	for key := range pm {
		keys[key] = true
	}
	merged := map[string]projectorchestration.EdgeSpec{}
	for key := range keys {
		be, bok := bm[key]
		le, lok := lm[key]
		pe, pok := pm[key]
		switch {
		case !bok:
			if lok && pok && !reflect.DeepEqual(le, pe) {
				return nil, false
			}
			if lok {
				merged[key] = le
			} else if pok {
				merged[key] = pe
			}
		case !lok:
			if pok && !reflect.DeepEqual(pe, be) {
				return nil, false
			}
		case !pok:
			if lok && !reflect.DeepEqual(le, be) {
				return nil, false
			}
		default:
			switch {
			case reflect.DeepEqual(le, be):
				merged[key] = pe
			case reflect.DeepEqual(pe, be) || reflect.DeepEqual(le, pe):
				merged[key] = le
			default:
				return nil, false
			}
		}
	}
	result := make([]projectorchestration.EdgeSpec, 0, len(merged))
	for _, key := range order {
		if edge, ok := merged[key]; ok {
			result = append(result, edge)
		}
	}
	return result, true
}

func edgeMap(edges []projectorchestration.EdgeSpec) (map[string]projectorchestration.EdgeSpec, []string, bool) {
	byKey := make(map[string]projectorchestration.EdgeSpec, len(edges))
	order := make([]string, 0, len(edges))
	for _, edge := range edges {
		key := edge.From + "\x00" + edge.To
		if _, exists := byKey[key]; exists {
			return nil, nil, false
		}
		byKey[key] = edge
		order = append(order, key)
	}
	return byKey, order, true
}

func sameExistingNodeOrder(baseOrder, localOrder []string, baseNodes map[string]projectorchestration.NodeSpec) bool {
	base := make([]string, 0, len(baseOrder))
	local := make([]string, 0, len(localOrder))
	for _, key := range baseOrder {
		if _, ok := baseNodes[key]; ok {
			base = append(base, key)
		}
	}
	for _, key := range localOrder {
		if _, ok := baseNodes[key]; ok {
			local = append(local, key)
		}
	}
	return sameSectionOrder(base, local)
}

func mergeNodeSpec(base, local, platform projectorchestration.NodeSpec) (projectorchestration.NodeSpec, bool) {
	b, _ := json.Marshal(base)
	l, _ := json.Marshal(local)
	p, _ := json.Marshal(platform)
	var bm, lm, pm map[string]json.RawMessage
	if json.Unmarshal(b, &bm) != nil || json.Unmarshal(l, &lm) != nil || json.Unmarshal(p, &pm) != nil {
		return projectorchestration.NodeSpec{}, false
	}
	merged := make(map[string]json.RawMessage, len(bm)+len(lm)+len(pm))
	fields := map[string]bool{}
	for field := range bm {
		fields[field] = true
	}
	for field := range lm {
		fields[field] = true
	}
	for field := range pm {
		fields[field] = true
	}
	for field := range fields {
		bv, bok := bm[field]
		lv, lok := lm[field]
		pv, pok := pm[field]
		switch {
		case sameJSONField(lv, lok, bv, bok):
			if pok {
				merged[field] = pv
			}
		case sameJSONField(pv, pok, bv, bok), sameJSONField(lv, lok, pv, pok):
			if lok {
				merged[field] = lv
			}
		default:
			return projectorchestration.NodeSpec{}, false
		}
	}
	raw, err := json.Marshal(merged)
	if err != nil {
		return projectorchestration.NodeSpec{}, false
	}
	var result projectorchestration.NodeSpec
	if json.Unmarshal(raw, &result) != nil || result.Key != base.Key {
		return projectorchestration.NodeSpec{}, false
	}
	return result, true
}

func sameJSONField(left json.RawMessage, leftOK bool, right json.RawMessage, rightOK bool) bool {
	return leftOK == rightOK && (!leftOK || string(left) == string(right))
}

func splitCanonicalDocument(content string) (header, body string, ok bool) {
	if !strings.HasPrefix(content, "---\n") {
		return "", "", false
	}
	const delimiter = "\n---\n\n"
	end := strings.Index(content[len("---\n"):], delimiter)
	if end < 0 {
		return "", "", false
	}
	end += len("---\n")
	return content[:end+len(delimiter)], content[end+len(delimiter):], true
}

func splitCanonicalSections(body string) (map[string]string, []string, bool) {
	const preamble = "\x00preamble"
	sections := map[string]string{preamble: ""}
	order := []string{preamble}
	current := preamble
	for _, line := range strings.SplitAfter(body, "\n") {
		if strings.HasPrefix(line, "## ") {
			key := strings.TrimSpace(strings.TrimSuffix(line, "\n"))
			if _, exists := sections[key]; exists {
				return nil, nil, false
			}
			current = key
			sections[current] = line
			order = append(order, current)
			continue
		}
		sections[current] += line
	}
	return sections, order, true
}

func sameSectionOrder(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}
