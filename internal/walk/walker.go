package walk

import (
	"context"
	"io/fs"
	"path/filepath"
	"sort"
)

// Files lists everything under root that is no folder. It follows no link, and
// a folder that can't be read is listed itself.
func Files(root string) ([]string, error) { return List(context.Background(), root, nil) }

// List is Files for a program that may be told to stop. tell hears now and then
// how many were found so far.
func List(ctx context.Context, root string, tell func(found int)) ([]string, error) {
	paths := []string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if path == root {
				return err
			}
			paths = append(paths, path)
			return nil
		}
		if d.IsDir() {
			return nil
		}

		paths = append(paths, path)
		if tell != nil && len(paths)%200 == 0 {
			tell(len(paths))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	return paths, nil
}
