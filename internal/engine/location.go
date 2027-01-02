package engine

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/djblackett/bootdev-hackathon/internal/utils"
)

// A report is a file that anyone could have written. Before a preview opens what
// it names, the path alone has to show that this is a file on this computer:
// asking Windows for a path on another one already sends the name of the person,
// and proof of the password, to it.

var device = regexp.MustCompile("(?i)^(con|prn|aux|nul|clock[$]|conin[$]|conout[$]|(com|lpt)[0-9¹²³])$")

// onThisComputer judges a path without asking the system. A drive letter may
// still stand for a network drive that the person connected.
func onThisComputer(path string, windows bool) bool {
	if strings.IndexFunc(path, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
		return false
	}
	if !windows {
		return strings.HasPrefix(path, "/") && filepath.ToSlash(filepath.Clean(path)) == path
	}
	path = strings.ReplaceAll(path, "/", `\`)
	if len(path) < 4 || path[1:3] != `:\` || (path[0]|0x20) < 'a' || (path[0]|0x20) > 'z' {
		return false // another computer, a device, or a path that depends on something
	}
	for part := range strings.SplitSeq(path[3:], `\`) {
		base, _, _ := strings.Cut(part, ".")
		if part == "" || strings.ContainsAny(part, `<>:"|?*`) || strings.TrimRight(part, ". ") != part || device.MatchString(strings.TrimSpace(base)) {
			return false // streams, devices, and names that Windows would change
		}
	}
	return true
}

// straight says whether no folder on the way is a link. It begins at the top,
// as asking for anything below a link would already follow it, and that can lead
// to another computer. What is missing is no link.
func straight(path string) bool {
	// The top of a share has nothing after its name, not even a separator.
	volume := filepath.VolumeName(path)
	top := volume + string(filepath.Separator)
	rest := strings.Trim(filepath.Clean(path)[len(volume):], string(filepath.Separator))
	for part := range strings.SplitSeq(filepath.Dir(rest), string(filepath.Separator)) {
		if part == "." {
			break
		}
		top = filepath.Join(top, part)
		st, err := os.Lstat(top)
		if err != nil {
			return true // the next check says why
		}
		if !st.IsDir() || st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return false
		}
	}
	return true
}

// RecordedLocal checks a path from a report before probing its destination.
// Check drive letters before even looking for links on a mapped drive.
func RecordedLocal(path string) bool {
	if !onThisComputer(path, runtime.GOOS == "windows") {
		return false
	}
	if runtime.GOOS == "windows" {
		volume := utils.VolumeOf(path)
		if volume != utils.VolumeLocal && volume != utils.VolumeRemovable {
			return false
		}
	}
	if !straight(path) {
		return false
	}
	// Statfs follows the last component. Reject a link before asking about its volume.
	st, err := os.Lstat(path)
	if err != nil {
		return errors.Is(err, os.ErrNotExist)
	}
	if st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || utils.InCloud(st) {
		return false
	}
	return runtime.GOOS == "windows" || utils.VolumeOf(path) != utils.VolumeNetwork
}

// LocalRecord also guards the files read when inspecting a recent job.
func (w Workspace) LocalRecord() bool {
	if !RecordedLocal(w.Dir) {
		return false
	}
	for _, name := range []string{JobFile, jobLock, UnfinishedDir, JournalFile} {
		st, err := os.Lstat(w.File(name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || utils.InCloud(st) {
			return false
		}
	}
	return true
}
