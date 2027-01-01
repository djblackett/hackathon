package extractors

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/evidence"
	"github.com/djblackett/bootdev-hackathon/internal/source"
	"github.com/richardlehane/mscfb"
	"github.com/richardlehane/msoleps"
)

// Legacy streams contain properties only. Body parsing belongs to an
// explicitly configured fallback.
func legacyInfo(path string) (info ExtractedFileInfo, err error) {
	info = NewExtractedFileInfo(path, "office", "")
	info.Observations = &evidence.Observations{Status: "identified"}
	defer func() {
		if recover() != nil {
			err = errors.New("invalid compound properties")
		}
	}()
	f, err := source.Open(path)
	if err != nil {
		return info, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return info, err
	}
	if st.Size() > 64<<20 {
		return info, fmt.Errorf("a compound file of more than 64 MB is %w", ErrBudget)
	}
	r, err := mscfb.New(f)
	if err != nil {
		return info, err
	}
	streams := 0
	for _, entry := range r.File {
		if len(entry.Path) > 0 {
			continue
		}
		if entry.Name != "SummaryInformation" && entry.Name != "DocumentSummaryInformation" {
			continue
		}
		streams++
		if streams > 2 || entry.Size > 256<<10 {
			info.Observations.Truncated = true
			continue
		}
		props, e := msoleps.NewFrom(io.LimitReader(entry, 256<<10))
		if e != nil {
			info.Observations.Status = "partial"
			info.Warnings = append(info.Warnings, "invalid OLE property set")
			continue
		}
		for _, p := range props.Property {
			if p == nil {
				continue
			}
			switch p.Name {
			case "Title", "Author", "Subject", "Company", "Manager", "Keywords":
				v := strings.TrimSpace(p.String())
				if v != "" && !strings.ContainsAny(v, "\x00�") {
					field := entry.Name + ":" + p.Name
					if info.Observations.Status != "partial" {
						info.Observations.Status = "properties-only"
					}
					if len(v) > 512 {
						info.Observations.Truncated = true
					}
					info.Metadata[field] = evidence.Clip(v, 512)
					if p.Name == "Title" && evidence.Meaningful(v) {
						info.TextSamples = append(info.TextSamples, TextSample{Source: field, Text: info.Metadata[field], Score: 0.62})
					}
				}
			}
		}
	}
	info.Warnings = append(info.Warnings, "legacy body parsing unavailable")
	return info, nil
}
