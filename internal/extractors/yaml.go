package extractors

import (
	"os"
	"sort"
	"strings"
)

type yamlExtractor struct{}

func (yamlExtractor) CanHandle(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".yml")
}

func (yamlExtractor) CanHandleType(detectedType string) bool { return detectedType == "yaml" }

func (yamlExtractor) Extract(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	_, keys, structured := yamlEvidence(string(b))
	if structured != "" {
		return structured, nil
	}
	return strings.Join(keys, " "), nil
}

func (yamlExtractor) ExtractInfo(path string) (ExtractedFileInfo, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return ExtractedFileInfo{}, err
	}

	content := string(b)
	info := NewExtractedFileInfo(path, "yaml", content)
	subject, keys, structured := yamlEvidence(content)
	if subject != "" {
		info.Metadata["subject"] = subject
		info.TextSamples = append([]TextSample{{
			Source: "yaml-title-field",
			Text:   subject,
			Score:  0.9,
		}}, info.TextSamples...)
	}
	if structured != "" {
		info.Metadata["structured"] = structured
		info.TextSamples = append(info.TextSamples, TextSample{
			Source: "yaml-structured",
			Text:   structured,
			Score:  0.82,
		})
	}
	if len(keys) > 0 {
		keyText := strings.Join(keys, " ")
		info.Metadata["keys"] = keyText
		info.TextSamples = append(info.TextSamples, TextSample{
			Source: "yaml-keys",
			Text:   keyText,
			Score:  0.74,
		})
	}
	if subject == "" && structured == "" && len(keys) == 0 {
		info.Warnings = append(info.Warnings, "could not extract yaml evidence")
	}
	return info, nil
}

func yamlEvidence(content string) (string, []string, string) {
	entries := parseYAMLScalars(content)
	if len(entries) == 0 {
		return "", nil, ""
	}

	for _, key := range []string{"title", "name", "subject", "description", "summary"} {
		if value := yamlFirstValue(entries, key); value != "" {
			return value, nil, ""
		}
	}

	keys := yamlTopLevelKeys(entries)
	return "", keys, yamlStructuredEvidence(entries)
}

type yamlScalar struct {
	Path  []string
	Value string
}

func parseYAMLScalars(content string) []yamlScalar {
	var entries []yamlScalar
	pathByIndent := map[int][]string{}
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimRight(rawLine, " \t\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || trimmed == "---" || trimmed == "..." {
			continue
		}
		trimmed = strings.TrimPrefix(trimmed, "- ")
		key, value, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = cleanYAMLScalar(value)
		if key == "" || strings.ContainsAny(key, "{}[]") {
			continue
		}

		indent := leadingYAMLIndent(line)
		parent := nearestYAMLParent(pathByIndent, indent)
		currentPath := append(append([]string(nil), parent...), key)
		pathByIndent[indent] = currentPath
		for existingIndent := range pathByIndent {
			if existingIndent > indent {
				delete(pathByIndent, existingIndent)
			}
		}
		if value == "" {
			continue
		}
		entries = append(entries, yamlScalar{Path: currentPath, Value: value})
	}
	return entries
}

func cleanYAMLScalar(value string) string {
	value = strings.TrimSpace(value)
	if idx := strings.Index(value, " #"); idx >= 0 {
		value = strings.TrimSpace(value[:idx])
	}
	value = strings.Trim(value, `"'`)
	return strings.Join(strings.Fields(value), " ")
}

func leadingYAMLIndent(line string) int {
	count := 0
	for _, r := range line {
		if r != ' ' {
			break
		}
		count++
	}
	return count
}

func nearestYAMLParent(pathByIndent map[int][]string, indent int) []string {
	var bestIndent = -1
	for candidate := range pathByIndent {
		if candidate < indent && candidate > bestIndent {
			bestIndent = candidate
		}
	}
	if bestIndent < 0 {
		return nil
	}
	return pathByIndent[bestIndent]
}

func yamlFirstValue(entries []yamlScalar, key string) string {
	for _, entry := range entries {
		if len(entry.Path) == 0 {
			continue
		}
		if strings.EqualFold(entry.Path[len(entry.Path)-1], key) {
			return entry.Value
		}
	}
	return ""
}

func yamlTopLevelKeys(entries []yamlScalar) []string {
	seen := map[string]bool{}
	for _, entry := range entries {
		if len(entry.Path) == 0 {
			continue
		}
		seen[entry.Path[0]] = true
	}
	keys := make([]string, 0, len(seen))
	for key := range seen {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	if len(keys) > 12 {
		keys = keys[:12]
	}
	return keys
}

func yamlStructuredEvidence(entries []yamlScalar) string {
	var candidates []string
	for _, entry := range entries {
		if len(entry.Path) == 0 || !usefulYAMLScalar(entry.Path, entry.Value) {
			continue
		}
		candidates = append(candidates, strings.Join(append(entry.Path, entry.Value), " "))
	}
	sort.Strings(candidates)
	if len(candidates) == 0 {
		return ""
	}
	return candidates[0]
}

func usefulYAMLScalar(path []string, value string) bool {
	if len(path) == 0 || len(strings.Fields(value)) == 0 {
		return false
	}
	last := strings.ToLower(path[len(path)-1])
	switch last {
	case "title", "name", "subject", "description", "summary", "question", "prompt", "heading", "label":
		return true
	default:
		return false
	}
}

func init() { Register(yamlExtractor{}) }
