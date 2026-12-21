package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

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
		id := c.Args().First()
		remoteDir := c.Args().Get(1)
		localDir := c.Args().Get(2)
		if localDir == "" {
			localDir = "./"
		}
		client, id, err := resolveRef(c, refSpecs["/v2/storages"], id)
		if err != nil {
			return err
		}
		if info, err := os.Stat(localDir); err != nil {
			if !os.IsNotExist(err) {
				return err
			}
			if err := os.MkdirAll(localDir, 0755); err != nil {
				return fmt.Errorf("creating %s: %w", localDir, err)
			}
		} else if !info.IsDir() {
			return fmt.Errorf("%s is not a directory", localDir)
		}

		localFiles, err := walkLocalDir(localDir)
		if err != nil {
			return fmt.Errorf("walking %s: %w", localDir, err)
		}
		remoteFiles, err := listStorageFilesRecursive(client, id, strings.TrimPrefix(remoteDir, "/"))
		if err != nil {
			return fmt.Errorf("listing %s: %w", remoteDir, err)
		}
		remoteRoot := strings.TrimPrefix(remoteDir, "/")

		sides := map[string]*syncSide{}
		for i := range localFiles {
			f := localFiles[i]
			side := sides[f.RelPath]
			if side == nil {
				side = &syncSide{relPath: f.RelPath}
				sides[f.RelPath] = side
			}
			side.local = &f
		}
		for i := range remoteFiles {
			entry := remoteFiles[i]
			rel := strings.TrimPrefix(strings.TrimPrefix(entry.Path, remoteRoot), "/")
			side := sides[rel]
			if side == nil {
				side = &syncSide{relPath: rel}
				sides[rel] = side
			}
			side.remote = &entry
		}

		var uploaded, downloaded, skipped int
		for _, side := range sides {
			remotePath := strings.TrimSuffix(remoteRoot, "/") + "/" + side.relPath
			localPath := filepath.Join(localDir, filepath.FromSlash(side.relPath))

			switch {
			case side.local != nil && side.remote == nil:
				if direction == syncDown {
					continue
				}
				fmt.Printf("↑ %s (new locally)\n", side.relPath)
				uploaded++
				if err := uploadOneFile(client, id, side.local.AbsPath, remotePath); err != nil {
					return fmt.Errorf("%s: %w", side.relPath, err)
				}
			case side.remote != nil && side.local == nil:
				if direction == syncUp {
					continue
				}
				fmt.Printf("↓ %s (new remotely)\n", side.relPath)
				downloaded++
				if err := downloadOneFile(client, id, side.remote.Path, localPath); err != nil {
					return fmt.Errorf("%s: %w", side.relPath, err)
				}
			case side.local != nil && side.remote != nil:
				localMTime := side.local.Info.ModTime().UTC()
				remoteMTime := side.remote.ModifiedAt.UTC()
				diff := localMTime.Sub(remoteMTime)
				switch {
				case diff > time.Second && direction != syncDown:
					fmt.Printf("↑ %s (local newer)\n", side.relPath)
					uploaded++
					if err := uploadOneFile(client, id, side.local.AbsPath, remotePath); err != nil {
						return fmt.Errorf("%s: %w", side.relPath, err)
					}
				case diff < -time.Second && direction != syncUp:
					fmt.Printf("↓ %s (remote newer)\n", side.relPath)
					downloaded++
					if err := downloadOneFile(client, id, side.remote.Path, localPath); err != nil {
						return fmt.Errorf("%s: %w", side.relPath, err)
					}
				default:
					skipped++
				}
			}
		}

		fmt.Printf("✓ Synced: %d uploaded, %d downloaded, %d up to date\n", uploaded, downloaded, skipped)
		return nil
	}
}
