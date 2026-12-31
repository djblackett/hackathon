package analyzecmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/urfave/cli/v2"

	"github.com/djblackett/bootdev-hackathon/internal/app"
	"github.com/djblackett/bootdev-hackathon/internal/engine"
	"github.com/djblackett/bootdev-hackathon/internal/resources"
)

// Workflow explains how the commands belong together, for the help.
const Workflow = `To put names and order into a folder of recovered files:

  doctor                        what is installed, and what this computer offers
  collections scan ./recovered  names, relations and groups, in one private folder
  collections review            decide about the groups, one after the other
  recover ./recovered           what survives in damaged files; --output writes it
  collections plan              a name and a folder for every file, to be edited
  collections check             test that plan

"analyze", "relate" and "combine" are the single steps of "collections scan",
for scripts. None of these commands changes, moves or deletes a source file,
and none sends anything over the network.

The exit status is 0 when all went well, 1 for an error, and 3 for a valid
result that is incomplete; the last line says why.`

const category = "Find names and groups"

// Commands are the ones that all programs share.
func Commands() []*cli.Command {
	all := []*cli.Command{Command(), RelateCommand(), CombineCommand(), CollectionsCommand(), RecoverCommand()}
	for _, c := range all {
		c.Category = category
	}
	return all
}

// Prepare gives a program short messages for wrong usage. Without it, a wrong
// flag prints the whole help, and an unknown command has the exit status of an
// incomplete result.
func Prepare(a *cli.App) {
	a.OnUsageError = usage
	if a.Action == nil {
		a.Action = choose
	}
	for _, c := range a.Commands {
		if c.Category == "" {
			c.Category = "Single tools"
		}
	}
	prepare(a.Commands)
}

func prepare(commands []*cli.Command) {
	for _, c := range commands {
		c.OnUsageError = usage
		if len(c.Subcommands) > 0 && c.Action == nil {
			c.Action = choose
		}
		prepare(c.Subcommands)
	}
}

func usage(c *cli.Context, err error, _ bool) error {
	return fmt.Errorf("%w; see %s --help", err, strings.TrimSpace(c.Command.HelpName))
}

// choose is what a command does that only holds others.
func choose(c *cli.Context) error {
	if err := UnknownCommand(c); err != nil {
		return err
	}
	return cli.ShowSubcommandHelp(c)
}

// UnknownCommand is the error for a word where a command was expected.
func UnknownCommand(c *cli.Context) error {
	if c.Args().First() == "" {
		return nil
	}
	word, hint := c.Args().First(), ""
	if cli.SuggestCommand != nil {
		// It always finds one, however different.
		if s := cli.SuggestCommand(c.Command.Subcommands, word); strings.Contains(s, `"`+word[:1]) {
			hint = " " + s
		}
	}
	return fmt.Errorf("unknown command %q.%s See %s --help", word, hint, strings.TrimSpace(c.Command.HelpName))
}

// Fail prints the error that ends a program and returns the exit status.
func Fail(program string, err error) int {
	fmt.Fprintf(os.Stderr, "%s: %s\n", program, err)
	return ExitCode(err)
}

// DoctorCommand checks what the shared commands can use.
func DoctorCommand() *cli.Command {
	return &cli.Command{Name: "doctor", Category: category, Usage: "show which optional parts are installed and what this computer offers", Action: func(c *cli.Context) error {
		if c.NArg() > 0 {
			return errors.New("doctor takes no arguments")
		}
		return Diagnose(c.Context, os.Stdout)
	}}
}

// Diagnose tells what analyze and collections can use on this computer.
func Diagnose(ctx context.Context, w io.Writer) error {
	e, config := engine.New(engine.Models{}.Substitute(visionCommand, vlmCommand, free)), engine.Defaults()
	config.Preferences.Profile = app.Deep // which would use every part
	found, err := e.Parts(ctx, config)
	if err != nil {
		return err
	}
	out := &printer{w: w}
	out.f("For analyze and collections scan. Every part is optional, and nothing is downloaded:\n")
	partLines(out, found)
	d := e.Device(ctx)
	size := func(mb int) string {
		if mb == resources.Unknown {
			return "unknown"
		}
		return fmt.Sprintf("%.1f GB", float64(mb)/1024)
	}
	out.f("processors: %d  memory free: %s  graphics memory free: %s  disk free: %s\n", d.Processors, size(d.Free.Memory), size(d.Free.GPU), size(d.Free.Disk))
	if d.WSL {
		out.f("under WSL, Windows can still promise %s; a model needs that too\n", size(d.Free.Commit))
	}
	return out.err
}
