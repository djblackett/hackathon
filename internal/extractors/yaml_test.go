package extractors

import (
	"os"
	"path/filepath"
	"testing"
)

func TestYAMLExtractorUsesTitleField(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workflow.yaml")
	content := `title: Incident Response Playbook
owner: security
steps:
  - name: Triage alert
`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	info, err := yamlExtractor{}.ExtractInfo(path)
	if err != nil {
		t.Fatal(err)
	}

	if !hasSample(info, "yaml-title-field", "Incident Response Playbook") {
		t.Fatalf("missing YAML title sample: %+v", info.TextSamples)
	}
	if info.Metadata["subject"] != "Incident Response Playbook" {
		t.Fatalf("subject = %q", info.Metadata["subject"])
	}
}

func TestYAMLExtractorUsesStructuredEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workflow.yml")
	content := `workflow:
  prompt: Rotate production API credentials
  owner: platform
`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	info, err := yamlExtractor{}.ExtractInfo(path)
	if err != nil {
		t.Fatal(err)
	}

	if !hasSample(info, "yaml-structured", "workflow prompt Rotate production API credentials") {
		t.Fatalf("missing YAML structured sample: %+v", info.TextSamples)
	}
}
