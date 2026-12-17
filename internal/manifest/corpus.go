package manifest

import (
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

// EntriesDir is the directory, relative to the corpus root, that holds one
// directory per entry.
const EntriesDir = "entries"

// ErrNotCorpus is returned when a directory has no entries directory.
var ErrNotCorpus = errors.New("not a corpus: " + EntriesDir + "/ is missing")

// EntryIDs returns the IDs of the entries in the corpus rooted at fsys, sorted.
// An entry is a directory directly under entries/. Files and hidden
// directories, such as .gitkeep, are not entries.
func EntryIDs(fsys fs.FS) ([]string, error) {
	dirents, err := fs.ReadDir(fsys, EntriesDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotCorpus
	}
	if err != nil {
		return nil, fmt.Errorf("listing %s: %w", EntriesDir, err)
	}

	ids := make([]string, 0, len(dirents))
	for _, d := range dirents {
		if d.IsDir() && !strings.HasPrefix(d.Name(), ".") {
			ids = append(ids, d.Name())
		}
	}
	sort.Strings(ids)
	return ids, nil
}
