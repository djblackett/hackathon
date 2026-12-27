package evidence

import "testing"

func TestMergeKeepsNativeFacts(t *testing.T) {
	base := FileEvidence{Observations: &Observations{Format: "pdf", Status: "partial", Properties: map[string]string{"pdf:Title": "Draft"}}, TextPreview: "�������������"}
	other := PartialEvidence{Source: SourceTika, Evidence: FileEvidence{TextPreview: "Readable text", Metadata: map[string]string{"title": "Published"}}}
	got := Merge(base, other)
	if got.Observations.Properties["pdf:Title"] != "Draft" || got.TextPreview != "Readable text" || got.Observations.Fallback == "" || base.Observations.Fallback != "" {
		t.Fatalf("%+v", got)
	}
}
