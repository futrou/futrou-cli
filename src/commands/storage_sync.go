package commands

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"futrou-cli/src/safefs"

	"github.com/urfave/cli/v2"
)

// syncSide is one side of a sync comparison: a file that exists locally,
// remotely, or both, keyed by its path relative to the sync roots.
type syncSide struct {
	relPath string
	local   *localFile
	remote  *storageFileEntry
}

// Directions of a sync: both ways, or only up (local to storage) or down (storage to local).
const (
	syncBoth = ""
	syncUp   = "up"
	syncDown = "down"
)

var storageSyncCommand = &cli.Command{
	Name:      "sync",
	Usage:     "Two-way sync between a local directory and a storage path by modification time",
	ArgsUsage: "<storage-name|id> [remote-path] [local-dir]",
	Action:    storageSyncAction(syncBoth),
}

var storageUploadCommand = &cli.Command{
	Name:        "upload",
	Usage:       "One-way sync from a local directory to a storage path: sends new and newer local files",
	ArgsUsage:   "<storage-name|id> [remote-path] [local-dir]",
	Description: "Like sync, but nothing is downloaded or changed locally, and nothing is deleted.",
	Action:      storageSyncAction(syncUp),
}

var storageDownloadCommand = &cli.Command{
	Name:        "download",
	Usage:       "One-way sync from a storage path to a local directory: fetches new and newer remote files",
	ArgsUsage:   "<storage-name|id> [remote-path] [local-dir]",
	Description: "Like sync, but nothing is uploaded, and nothing is deleted.",
	Action:      storageSyncAction(syncDown),
}

func storageSyncAction(direction string) cli.ActionFunc {
	return func(c *cli.Context) error {
		remoteDir := c.Args().Get(1)
		localDir := c.Args().Get(2)
		if localDir == "" {
			localDir = "./"
		}
		client, id, err := resolveRef(c, refSpecs["/v2/storages"], c.Args().First())
		if err != nil {
			return err
		}
		if err := ensureLocalDir(localDir); err != nil {
			return err
		}

		localFiles, err := walkLocalDir(localDir)
		if err != nil {
			return fmt.Errorf("walking %s: %w", localDir, err)
		}
		remoteRoot := strings.TrimPrefix(remoteDir, "/")
		remoteFiles, err := listStorageFilesRecursive(client, id, remoteRoot)
		// an upload creates the folder it goes into
		if err != nil && !(direction != syncDown && errors.Is(err, errRemoteFolderMissing)) {
			return fmt.Errorf("listing %s: %w", remoteDir, err)
		}

		sides := pairSyncSides(localFiles, remoteFiles, remoteRoot)
		// every name is checked before anything is transferred
		names := make(map[string]string, len(sides))
		for _, side := range sides {
			if names[side.relPath], err = localName(side.relPath); err != nil {
				return err
			}
		}
		var dir *os.Root
		if direction != syncUp {
			if dir, err = safefs.OpenDir(localDir); err != nil {
				return err
			}
			defer dir.Close()
		}
		var uploaded, downloaded, skipped int
		for _, side := range sides {
			remotePath := strings.TrimSuffix(remoteRoot, "/") + "/" + side.relPath

			action, reason := decideSync(side, direction)
			switch action {
			case syncUpload:
				fmt.Printf("↑ %s (%s)\n", side.relPath, reason)
				uploaded++
				if err := uploadOneFile(client, id, side.local.AbsPath, remotePath); err != nil {
					return fmt.Errorf("%s: %w", side.relPath, err)
				}
			case syncDownload:
				fmt.Printf("↓ %s (%s)\n", side.relPath, reason)
				downloaded++
				if err := downloadInto(client, id, side.remote.Path, dir, names[side.relPath]); err != nil {
					return fmt.Errorf("%s: %w", side.relPath, err)
				}
			case syncUpToDate:
				skipped++
			}
		}

		fmt.Printf("✓ Synced: %d uploaded, %d downloaded, %d up to date\n", uploaded, downloaded, skipped)
		return nil
	}
}

// ensureLocalDir makes sure dir exists as a folder, creating it when it is missing.
func ensureLocalDir(dir string) error {
	info, err := os.Stat(dir)
	if os.IsNotExist(err) {
		root, err := safefs.OpenDir(dir)
		if err != nil {
			return fmt.Errorf("creating %s: %w", dir, err)
		}
		return root.Close()
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	return nil
}

// pairSyncSides matches the local and the remote files by their path relative to
// the sync roots, and returns the pairs in path order.
func pairSyncSides(localFiles []localFile, remoteFiles []storageFileEntry, remoteRoot string) []*syncSide {
	byPath := map[string]*syncSide{}
	side := func(rel string) *syncSide {
		if byPath[rel] == nil {
			byPath[rel] = &syncSide{relPath: rel}
		}
		return byPath[rel]
	}
	for i := range localFiles {
		side(localFiles[i].RelPath).local = &localFiles[i]
	}
	for i := range remoteFiles {
		rel := strings.TrimPrefix(strings.TrimPrefix(remoteFiles[i].Path, remoteRoot), "/")
		side(rel).remote = &remoteFiles[i]
	}
	sides := make([]*syncSide, 0, len(byPath))
	for _, s := range byPath {
		sides = append(sides, s)
	}
	sort.Slice(sides, func(i, j int) bool { return sides[i].relPath < sides[j].relPath })
	return sides
}

// syncAction is what a sync does with one file.
type syncAction int

const (
	syncIgnore   syncAction = iota // a file the direction does not cover
	syncUpToDate                   // on both sides, and neither is newer by more than a second
	syncUpload
	syncDownload
)

// syncTolerance is how much two modification times may differ and still count as the same.
const syncTolerance = time.Second

// decideSync says what to do with a file, and why, for a direction of the sync.
func decideSync(side *syncSide, direction string) (action syncAction, reason string) {
	switch {
	case side.local != nil && side.remote == nil:
		if direction == syncDown {
			return syncIgnore, ""
		}
		return syncUpload, "new locally"
	case side.remote != nil && side.local == nil:
		if direction == syncUp {
			return syncIgnore, ""
		}
		return syncDownload, "new remotely"
	case side.local == nil:
		return syncIgnore, ""
	}
	diff := side.local.Info.ModTime().UTC().Sub(side.remote.ModifiedAt.UTC())
	switch {
	case diff > syncTolerance && direction != syncDown:
		return syncUpload, "local newer"
	case diff < -syncTolerance && direction != syncUp:
		return syncDownload, "remote newer"
	}
	return syncUpToDate, ""
}
