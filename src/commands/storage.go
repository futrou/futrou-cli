package commands

import (
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"futrou-cli/src/services"
	"futrou-cli/src/utils"

	"github.com/urfave/cli/v2"
)

var storageCommand = &cli.Command{
	Name:  "storage",
	Usage: "Manage persistent storage",
	Subcommands: []*cli.Command{
		{
			Name:  "ls",
			Usage: "List storages (--project: only one project)",
			Flags: []cli.Flag{
				workspaceFlag,
				projectFlag,
			},
			Action: func(c *cli.Context) error {
				query, err := listQuery(c)
				if err != nil {
					return err
				}
				client, err := requireAuth(c)
				if err != nil {
					return err
				}
				spin := startProgress(c, "Listing storages...")
				defer spin.done()
				var result []interface{}
				if _, err := client.RequestInto("GET", "/v2/storages"+query, nil, &result); err != nil {
					return err
				}
				if isJSON(c) {
					return printJSON(result)
				}
				withProjectNames(client, query, result)
				withStorageUsage(client, result)
				spin.done()
				printTable(result, []string{"id", "name", "project", "size", "usage", "createdAt"})
				return nil
			},
		},
		{
			Name:      "show",
			Usage:     "Show a storage by name or ID",
			ArgsUsage: "<name|id>",
			Action:    showAction("storage", "/v2/storages"),
		},
		{
			Name:  "create",
			Usage: "Create storages in the default project, or in --project",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "name", Usage: "Storage name (or give one or more as arguments)"},
				&cli.StringFlag{Name: "size", Usage: "Size (10, 512M, 1G)", DefaultText: "set by Cloud"},
				workspaceFlag,
				projectFlag,
			},
			Action: createAction(specFor("storage", "/v2/storages"), "name", "name", func(c *cli.Context) (map[string]interface{}, error) {
				return storageSizeField(c)
			}),
		},
		{
			Name:      "update",
			Usage:     "Update a storage",
			ArgsUsage: "<name|id>",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "name", Usage: "New name"},
				&cli.StringFlag{Name: "size", Usage: "New size (10, 512M, 1G)"},
			},
			Action: updateAction(specFor("storage", "/v2/storages"), []string{"name"}, func(c *cli.Context) (map[string]interface{}, error) {
				body, err := storageSizeField(c)
				if err != nil {
					return nil, err
				}
				if v := c.String("name"); v != "" {
					body["name"] = v
				}
				return body, nil
			}),
		},
		{
			Name:      "rm",
			Usage:     "Delete a storage",
			ArgsUsage: "<name|id>",
			Action:    rmAction("storage", "/v2/storages"),
		},
		{
			Name:  "instance",
			Usage: "Manage storage instances",
			Subcommands: []*cli.Command{
				{
					Name:      "ls",
					Usage:     "List storage instances",
					ArgsUsage: "<name|id>",
					Action:    storageInstancesAction,
				},
			},
			// "instance <id>" keeps working as a shorthand for "instance ls <id>".
			ArgsUsage: "<name|id>",
			Action:    storageInstancesAction,
		},
		{
			Name:      "metrics",
			Usage:     "Get storage metrics",
			ArgsUsage: "<name|id>",
			Action:    metricsAction("storage", "/v2/storages"),
		},
		{
			Name:      "logs",
			Usage:     "View storage logs",
			ArgsUsage: "<name|id>",
			Flags:     logFlags,
			Action:    resourceLogsAction("storage", "/v2/storages", logOptions{hasTail: true, tailOmit: []string{"offset", "limit"}}),
		},
		storageFilesCommand,
		storageSyncCommand,
		storageUploadCommand,
		storageDownloadCommand,
	},
}

// listStoragesForProject lists storages scoped to a single workspace and
// project. GET /v2/storages requires at least one of workspaceId/projectId
// to be given, unlike most other list endpoints.
func listStoragesForProject(client *services.ApiClient, workspaceID, projectID string) ([]interface{}, error) {
	var result []interface{}
	_, err := client.RequestInto("GET", "/v2/storages?workspaceId="+workspaceID+"&projectId="+projectID, nil, &result)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// storagePath joins a storage ID and an in-storage file path into the
// wildcard route used by the files API, e.g. /v2/storages/<id>/files/<path>.
func storagePath(base, id, filePath string) string {
	filePath = strings.TrimPrefix(filePath, "/")
	if filePath == "" {
		return "/v2/storages/" + id + "/" + base
	}
	return "/v2/storages/" + id + "/" + base + "/" + filePath
}

// storageFileEntry mirrors one entry returned by GET /v2/storages/<id>/files
// (and the single-path info variant): {name, path, isDir, size, contentType,
// modifiedAt, etag}.
type storageFileEntry struct {
	Name        string    `json:"name"`
	Path        string    `json:"path"`
	IsDir       bool      `json:"isDir"`
	Size        int64     `json:"size"`
	ContentType string    `json:"contentType,omitempty"`
	ModifiedAt  time.Time `json:"modifiedAt"`
	ETag        string    `json:"etag,omitempty"`
}

type storageFileList struct {
	Entries []storageFileEntry `json:"entries"`
	Limit   int                `json:"limit"`
	Offset  int                `json:"offset"`
	Path    string             `json:"path"`
	Total   int                `json:"total"`
}

const storageListPageSize = 200

// listStorageFilesRecursive lists every file (not directories) under
// remotePath in storage id, paging through the API and descending into
// subdirectories. Returned entry paths are relative to the storage root.
func listStorageFilesRecursive(client *services.ApiClient, id, remotePath string) ([]storageFileEntry, error) {
	var files []storageFileEntry
	dirs := []string{remotePath}
	seen := map[string]bool{}
	for len(dirs) > 0 {
		dir := dirs[0]
		dirs = dirs[1:]
		if seen[dir] {
			continue
		}
		seen[dir] = true

		offset := 0
		for {
			requestPath := storagePath("files", id, dir)
			requestPath += fmt.Sprintf("?limit=%d&offset=%d", storageListPageSize, offset)
			var page storageFileList
			status, err := client.RequestInto("GET", requestPath, nil, &page)
			if err != nil {
				return nil, err
			}
			if status >= 400 {
				return nil, fmt.Errorf("listing %s: request failed with status %d", dir, status)
			}
			for _, entry := range page.Entries {
				if entry.IsDir {
					dirs = append(dirs, entry.Path)
					continue
				}
				files = append(files, entry)
			}
			offset += len(page.Entries)
			if len(page.Entries) == 0 || offset >= page.Total {
				break
			}
		}
	}
	return files, nil
}

// resolveStorageTargets expands a glob pattern into the file entries it
// matches, by listing a full recursive directory tree rooted at the
// pattern's non-glob prefix and filtering client-side. Callers are expected
// to have already handled the non-glob (exact path) case themselves.
func resolveStorageTargets(client *services.ApiClient, id, target string) ([]storageFileEntry, error) {
	target = strings.TrimPrefix(target, "/")
	root := utils.GlobRoot(target)
	all, err := listStorageFilesRecursive(client, id, root)
	if err != nil {
		return nil, err
	}
	if target == "" { // the whole storage
		return all, nil
	}
	matched := make([]storageFileEntry, 0, len(all))
	for _, entry := range all {
		if utils.GlobMatch(target, entry.Path) {
			matched = append(matched, entry)
		}
	}
	return matched, nil
}

// localFile describes one local file discovered by resolveLocalTargets,
// with a path relative to the resolution root for mapping to remote paths.
type localFile struct {
	AbsPath string
	RelPath string
	Info    os.FileInfo
}

// resolveLocalTargets expands a local path argument (file, directory, or
// glob) into the concrete files it selects, with slash-separated relative
// paths suitable for joining onto a remote prefix.
func resolveLocalTargets(target string) ([]localFile, error) {
	target = filepath.Clean(target)
	if !utils.HasGlobMeta(target) {
		info, err := os.Stat(target)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return []localFile{{AbsPath: target, RelPath: filepath.Base(target), Info: info}}, nil
		}
		return walkLocalDir(target)
	}

	root := utils.GlobRoot(filepath.ToSlash(target))
	if root == "" {
		root = "."
	}
	var matched []localFile
	err := filepath.Walk(root, func(walkPath string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		slashPath := filepath.ToSlash(walkPath)
		if utils.GlobMatch(target, slashPath) {
			rel, err := filepath.Rel(root, walkPath)
			if err != nil {
				rel = walkPath
			}
			matched = append(matched, localFile{AbsPath: walkPath, RelPath: filepath.ToSlash(rel), Info: info})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return matched, nil
}

// walkLocalDir lists every regular and special file below root, links and
// hidden files included: a storage sync copies the folder as it is, unlike a
// statico upload, which leaves hidden files and links out of a website.
func walkLocalDir(root string) ([]localFile, error) {
	var files []localFile
	err := filepath.Walk(root, func(walkPath string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, walkPath)
		if err != nil {
			rel = walkPath
		}
		files = append(files, localFile{AbsPath: walkPath, RelPath: filepath.ToSlash(rel), Info: info})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

func uploadOneFile(client *services.ApiClient, id, localPath, remotePath string) error {
	file, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("opening %s: %w", localPath, err)
	}
	defer file.Close()
	_, status, err := client.UploadFile(storagePath("files", id, remotePath), "application/octet-stream", file)
	if err != nil {
		return err
	}
	if status >= 400 {
		return fmt.Errorf("uploading %s: request failed with status %d", remotePath, status)
	}
	return nil
}

func downloadOneFile(client *services.ApiClient, id, remotePath, localPath string) error {
	data, _, status, err := client.DownloadFile(storagePath("files", id, remotePath))
	if err != nil {
		return err
	}
	if status >= 400 {
		return fmt.Errorf("downloading %s: request failed with status %d", remotePath, status)
	}
	if dir := filepath.Dir(localPath); dir != "." {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("creating %s: %w", dir, err)
		}
	}
	if err := os.WriteFile(localPath, data, 0644); err != nil {
		return fmt.Errorf("writing %s: %w", localPath, err)
	}
	return nil
}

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

// fileEntries is the list of a folder's files: the API answers a folder with {"entries": [...], "total": ...} and a
// search with the list itself. printTable shows a list as a table and anything else as JSON.
func fileEntries(result interface{}) interface{} {
	if folder, ok := result.(map[string]interface{}); ok {
		if entries, ok := folder["entries"]; ok {
			return entries
		}
	}
	return result
}

var storageFilesCommand = &cli.Command{
	Name:  "file",
	Usage: "Manage files within a storage",
	Subcommands: []*cli.Command{
		{
			Name:      "ls",
			Usage:     "List or search files in a storage; the path may be a glob (e.g. images/*, **/*.log)",
			ArgsUsage: "<storage-name|id> [path-or-glob]",
			Flags: []cli.Flag{
				&cli.StringFlag{Name: "query", Usage: "Search query"},
			},
			Action: func(c *cli.Context) error {
				id := c.Args().First()
				target := c.Args().Get(1)
				client, id, err := resolveRef(c, refSpecs["/v2/storages"], id)
				if err != nil {
					return err
				}

				if q := c.String("query"); q != "" {
					requestPath := storagePath("files", id, target) + "?query=" + q
					var result interface{}
					_, err := client.RequestInto("GET", requestPath, nil, &result)
					if err != nil {
						return err
					}
					if isJSON(c) {
						return printJSON(result)
					}
					printTable(fileEntries(result), []string{"name", "path", "size", "modifiedAt"})
					return nil
				}

				if target == "" || !utils.HasGlobMeta(target) {
					requestPath := storagePath("files", id, target)
					var result interface{}
					_, err := client.RequestInto("GET", requestPath, nil, &result)
					if err != nil {
						return err
					}
					if isJSON(c) {
						return printJSON(result)
					}
					printTable(fileEntries(result), []string{"name", "path", "size", "modifiedAt"})
					return nil
				}

				matches, err := resolveStorageTargets(client, id, target)
				if err != nil {
					return err
				}
				if isJSON(c) {
					return printJSON(matches)
				}
				printTable(matches, []string{"name", "path", "size", "modifiedAt"})
				return nil
			},
		},
		{
			Name:      "info",
			Usage:     "Inspect file or folder metadata",
			ArgsUsage: "<storage-name|id> <path>",
			Action: func(c *cli.Context) error {
				id := c.Args().First()
				filePath := c.Args().Get(1)
				if id == "" || filePath == "" {
					return fmt.Errorf("storage name or ID and path required")
				}
				client, id, err := resolveRef(c, refSpecs["/v2/storages"], id)
				if err != nil {
					return err
				}
				var result interface{}
				_, err = client.RequestInto("GET", storagePath("files", id, filePath)+"?info=true", nil, &result)
				if err != nil {
					return err
				}
				return printJSON(result)
			},
		},
		{
			Name:      "download",
			Usage:     "Download a file, folder, or glob match from a storage (the whole storage into ./ by default)",
			ArgsUsage: "<storage-name|id> [remote-path-or-glob] [local-path]",
			Action: func(c *cli.Context) error {
				id := c.Args().First()
				remoteTarget := c.Args().Get(1)
				localPath := c.Args().Get(2)
				if localPath == "" {
					localPath = "./"
				}
				if id == "" {
					return fmt.Errorf("storage name or ID required")
				}
				client, id, err := resolveRef(c, refSpecs["/v2/storages"], id)
				if err != nil {
					return err
				}

				if remoteTarget != "" && !utils.HasGlobMeta(remoteTarget) {
					var info storageFileEntry
					_, err := client.RequestInto("GET", storagePath("files", id, remoteTarget)+"?info=true", nil, &info)
					if err != nil {
						return err
					}
					if !info.IsDir {
						if err := downloadOneFile(client, id, remoteTarget, localPath); err != nil {
							return err
						}
						fmt.Printf("✓ Downloaded to %s\n", localPath)
						return nil
					}
					// remoteTarget is a directory: fall through to recursive download.
				}

				matches, err := resolveStorageTargets(client, id, remoteTarget)
				if err != nil {
					return err
				}
				if len(matches) == 0 {
					return fmt.Errorf("no files matched %q", remoteTarget)
				}
				root := utils.GlobRoot(strings.TrimPrefix(remoteTarget, "/"))
				count := 0
				for _, entry := range matches {
					rel := strings.TrimPrefix(strings.TrimPrefix(entry.Path, root), "/")
					dest := filepath.Join(localPath, filepath.FromSlash(rel))
					if err := downloadOneFile(client, id, entry.Path, dest); err != nil {
						return fmt.Errorf("%s: %w", entry.Path, err)
					}
					count++
				}
				fmt.Printf("✓ Downloaded %d file(s) to %s\n", count, localPath)
				return nil
			},
		},
		{
			Name:      "upload",
			Usage:     "Upload a file, folder, or glob match to a storage (the current folder into the root of the storage by default)",
			ArgsUsage: "<storage-name|id> [local-path-or-glob] [remote-path]",
			Action: func(c *cli.Context) error {
				id := c.Args().First()
				localTarget := c.Args().Get(1)
				remotePath := c.Args().Get(2)
				if localTarget == "" {
					localTarget = "./"
				}
				if id == "" {
					return fmt.Errorf("storage name or ID required")
				}
				client, id, err := resolveRef(c, refSpecs["/v2/storages"], id)
				if err != nil {
					return err
				}

				info, statErr := os.Stat(localTarget)
				if statErr == nil && !info.IsDir() && !utils.HasGlobMeta(localTarget) {
					if err := uploadOneFile(client, id, localTarget, remotePath); err != nil {
						return err
					}
					fmt.Println("✓ File uploaded")
					return nil
				}

				files, err := resolveLocalTargets(localTarget)
				if err != nil {
					return err
				}
				if len(files) == 0 {
					return fmt.Errorf("no local files matched %q", localTarget)
				}
				for _, f := range files {
					dest := strings.TrimSuffix(remotePath, "/") + "/" + f.RelPath
					if err := uploadOneFile(client, id, f.AbsPath, dest); err != nil {
						return fmt.Errorf("%s: %w", f.AbsPath, err)
					}
				}
				fmt.Printf("✓ Uploaded %d file(s)\n", len(files))
				return nil
			},
		},
		{
			Name:      "mkdir",
			Usage:     "Create a folder in a storage",
			ArgsUsage: "<storage-name|id> <path>",
			Action: func(c *cli.Context) error {
				id := c.Args().First()
				dirPath := c.Args().Get(1)
				if id == "" || dirPath == "" {
					return fmt.Errorf("storage name or ID and path required")
				}
				client, id, err := resolveRef(c, refSpecs["/v2/storages"], id)
				if err != nil {
					return err
				}
				_, err = client.RequestInto("POST", storagePath("files/mkdir", id, dirPath), nil, nil)
				if err != nil {
					return err
				}
				fmt.Println("✓ Folder created")
				return nil
			},
		},
		{
			Name:      "move",
			Usage:     "Move or rename a file or folder in a storage",
			ArgsUsage: "<storage-name|id> <path> <destination>",
			Action: func(c *cli.Context) error {
				id := c.Args().First()
				srcPath := c.Args().Get(1)
				dest := c.Args().Get(2)
				if id == "" || srcPath == "" || dest == "" {
					return fmt.Errorf("storage name or ID, path, and destination required")
				}
				client, id, err := resolveRef(c, refSpecs["/v2/storages"], id)
				if err != nil {
					return err
				}
				body := map[string]interface{}{"dest": dest}
				_, err = client.RequestInto("POST", storagePath("files/move", id, srcPath), body, nil)
				if err != nil {
					return err
				}
				fmt.Println("✓ Moved")
				return nil
			},
		},
		{
			Name:      "rm",
			Usage:     "Delete a file, folder, or glob match in a storage",
			ArgsUsage: "<storage-name|id> <path-or-glob>",
			Flags: []cli.Flag{
				&cli.BoolFlag{Name: "recursive", Usage: "Delete folders recursively"},
			},
			Action: func(c *cli.Context) error {
				id := c.Args().First()
				target := c.Args().Get(1)
				if id == "" || target == "" {
					return fmt.Errorf("storage name or ID and path required")
				}
				client, id, err := resolveRef(c, refSpecs["/v2/storages"], id)
				if err != nil {
					return err
				}

				if !utils.HasGlobMeta(target) {
					requestPath := storagePath("files", id, target)
					if c.Bool("recursive") {
						requestPath += "?recursive=true"
					}
					_, err := client.RequestInto("DELETE", requestPath, nil, nil)
					if err != nil {
						return err
					}
					fmt.Println("✓ Deleted")
					return nil
				}

				matches, err := resolveStorageTargets(client, id, target)
				if err != nil {
					return err
				}
				if len(matches) == 0 {
					return fmt.Errorf("no files matched %q", target)
				}
				for _, entry := range matches {
					status, err := client.RequestInto("DELETE", storagePath("files", id, entry.Path), nil, nil)
					if err != nil {
						return err
					}
					if status >= 400 {
						return fmt.Errorf("deleting %s: request failed with status %d", entry.Path, status)
					}
				}
				fmt.Printf("✓ Deleted %d file(s)\n", len(matches))
				return nil
			},
		},
	},
}

var storageInstancesAction = func(c *cli.Context) error {
	id := c.Args().First()
	client, id, err := resolveRef(c, refSpecs["/v2/storages"], id)
	if err != nil {
		return err
	}
	var result interface{}
	_, err = client.RequestInto("GET", "/v2/storages/"+id+"/instances", nil, &result)
	if err != nil {
		return err
	}
	if isJSON(c) {
		return printJSON(result)
	}
	printTable(result, []string{"id", "status", "createdAt"})
	return nil
}

// storageSizeField is the "size" of a storage from --size: GB, or with a unit.
func storageSizeField(c *cli.Context) (map[string]interface{}, error) {
	fields := map[string]interface{}{}
	if c.IsSet("size") {
		size, err := utils.ParseStorageGB(c.String("size"))
		if err != nil {
			return nil, fmt.Errorf("--size: %w", err)
		}
		fields["size"] = size
	}
	return fields, nil
}

// withStorageUsage adds "usage", how much of a storage is used ("1.2 GiB (8%)"), to
// every row of a listing. The list does not carry it: it is the latest sample in the
// metrics of each storage, read with a few requests at a time. A storage whose
// metrics cannot be read shows "-".
func withStorageUsage(client *services.ApiClient, rows []interface{}) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for _, row := range rows {
		storage, ok := row.(map[string]interface{})
		if !ok {
			continue
		}
		id, _ := storage["id"].(string)
		if id == "" {
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			var metrics map[string]interface{}
			if _, err := client.RequestInto("GET", "/v2/storages/"+url.PathEscape(id)+"/metrics", nil, &metrics); err == nil {
				if usage, ok := storageUsage(metrics); ok {
					storage["usage"] = usage
				}
			}
		}()
	}
	wg.Wait()
}

// storageUsage reads the used and total bytes of the latest sample from the
// metrics of a storage, which are either the sample itself or one per window
// ("sizeBytes" and "availableBytes" in each).
func storageUsage(metrics map[string]interface{}) (string, bool) {
	candidates := []map[string]interface{}{metrics}
	windows := make([]string, 0, len(metrics))
	for name := range metrics {
		windows = append(windows, name)
	}
	sort.Strings(windows)
	for _, name := range windows {
		if window, ok := metrics[name].(map[string]interface{}); ok {
			candidates = append(candidates, window)
		}
	}
	for _, candidate := range candidates {
		size, sizeOK := candidate["sizeBytes"].(float64)
		available, availableOK := candidate["availableBytes"].(float64)
		if !sizeOK || !availableOK || size <= 0 {
			continue
		}
		used := max(size-available, 0)
		return fmt.Sprintf("%s (%d%%)", sizeInGB(used), int(math.Round(used/size*100))), true
	}
	return "", false
}

// sizeInGB writes a number of bytes as "1.2 GiB", or in MiB below one gibibyte.
func sizeInGB(bytes float64) string {
	const mb, gb = 1 << 20, 1 << 30
	switch {
	case bytes >= gb:
		return trimFloat1(bytes/gb) + " GiB"
	case bytes >= mb:
		return trimFloat1(bytes/mb) + " MiB"
	case bytes > 0:
		return "<1 MiB"
	}
	return "0 GiB"
}

func trimFloat1(v float64) string {
	return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64)
}
