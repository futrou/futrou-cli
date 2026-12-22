package statico

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"futrou-cli/src/safefs"
)

// ArchiveFormat is the archive format a file name asks for: zip for .zip,
// tar.gz otherwise.
func ArchiveFormat(file string) string {
	if strings.HasSuffix(strings.ToLower(file), ".zip") {
		return "zip"
	}
	return "tar.gz"
}

// ArchiveName is the default file name of a downloaded version.
func ArchiveName(st Statico, version string) string {
	return unsafeName.ReplaceAllString(st.Name, "_") + "-" + unsafeName.ReplaceAllString(version, "_") + ".tar.gz"
}

// ArchivePath is where a download of version goes: file, else the default name;
// inside file when that is an existing folder.
func ArchivePath(st Statico, version, file string) string {
	if file == "" {
		return ArchiveName(st, version)
	}
	if info, err := os.Stat(file); err == nil && info.IsDir() {
		return filepath.Join(file, ArchiveName(st, version))
	}
	return file
}

// DownloadArchive downloads a version (empty is the latest one, "active" the served one) as
// one archive, in the format of file's extension (.zip, else .tar.gz). The
// archive is written to a temporary file next to file and renamed when whole, so
// a failed download leaves nothing behind. It returns the version's name.
func DownloadArchive(c Client, st Statico, version, file string) (string, error) {
	if version == "" {
		versions, err := ListStaticoVersions(c, st)
		if err != nil {
			return "", err
		}
		latest, err := LatestVersion(versions)
		if err != nil {
			return "", err
		}
		version = latest.Name
	}
	v, err := GetStaticoVersion(c, st, version)
	if err != nil {
		return "", err
	}
	file = ArchivePath(st, v.Name, file)
	root, name, err := safefs.Open(file)
	if err != nil {
		return "", fmt.Errorf("cannot write %s: %w", file, unwrapPathError(err))
	}
	defer root.Close()
	tmp, tmpName, err := safefs.CreateTemp(root, filepath.Dir(name), ".download-")
	if err != nil {
		return "", fmt.Errorf("cannot write in %s: %w", filepath.Dir(file), unwrapPathError(err))
	}
	defer root.Remove(tmpName)
	path := "/v2/storages/" + url.PathEscape(v.storage(st)) + "/archive?path=" + url.QueryEscape(v.Name) + "&format=" + ArchiveFormat(file)
	status, err := c.Stream(path, tmp)
	if cerr := tmp.Close(); err == nil && cerr != nil {
		err = cerr
	}
	if err := failed("downloading version "+v.Name, status, err); err != nil {
		return "", err
	}
	if err := root.Chmod(tmpName, 0o644); err != nil {
		return "", err
	}
	if err := root.Rename(tmpName, name); err != nil {
		return "", fmt.Errorf("cannot write %s: %w", file, unwrapPathError(err))
	}
	return v.Name, nil
}

// ActivateVersion serves the named version, an older completed one being a rollback.
func ActivateVersion(c Client, st Statico, version string) error {
	status, err := c.RequestInto("POST", st.Path()+"/versions/"+url.PathEscape(version)+"/activate", nil, &struct{}{})
	return failed("activating version "+version, status, err)
}

// VersionExists reports whether the website has a version of that name.
func VersionExists(c Client, st Statico, name string) (bool, error) {
	var v StaticoVersion
	status, err := c.RequestInto("GET", st.Path()+"/versions/"+url.PathEscape(name), nil, &v)
	if versionMissing(status, err) {
		return false, nil
	}
	return v.Name != "", failed("reading version "+name, status, err)
}

// DeleteVersion deletes a version with its files; the API refuses the served one.
func DeleteVersion(c Client, st Statico, version string) error {
	status, err := c.RequestInto("DELETE", st.Path()+"/versions/"+url.PathEscape(version), nil, &struct{}{})
	return failed("deleting version "+version, status, err)
}

// LatestVersion is the completed version with the highest number.
func LatestVersion(versions []StaticoVersion) (*StaticoVersion, error) {
	var best *StaticoVersion
	for i := range versions {
		v := &versions[i]
		if v.Status == "completed" && (best == nil || v.Number > best.Number) {
			best = v
		}
	}
	if best == nil {
		return nil, fmt.Errorf("no completed version")
	}
	return best, nil
}
