package analyzecmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/urfave/cli/v2"

	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

// newReport says early that a report cannot be written. An hour of work should
// not end with this message.
func newReport(c *cli.Context) error {
	path := c.String("report")
	if path == "" {
		return nil
	}
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("the report %q exists already", path)
	}
	if st, err := os.Stat(filepath.Dir(path)); err != nil || !st.IsDir() {
		return fmt.Errorf("the folder for the report, %q, does not exist", filepath.Dir(path))
	}
	return utils.CheckPath(path)
}

// deliver writes a result to --report and prints it, as a list or with --json.
func deliver(c *cli.Context, result any, list func(io.Writer) error) error {
	if path := c.String("report"); path != "" {
		if err := utils.PrivateJSON(path, result, false); err != nil {
			return err
		}
	}
	if c.Bool("json") {
		return utils.EncodeJSON(os.Stdout, result)
	}
	return list(os.Stdout)
}
