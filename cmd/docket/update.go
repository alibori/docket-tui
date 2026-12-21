package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"time"
)

// releasesURL is where .github/workflows/release.yml publishes the binaries.
const releasesURL = "https://github.com/alibori/docket-tui/releases"

// maxDownload is far above the size of a release (about 10 MB): it only
// stops a wrong answer from filling the memory.
const maxDownload = 200 << 20

var releaseVersion = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// selfUpdate updates the running program and says what it did.
func selfUpdate() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find the docket program: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	msg, err := update(ctx, releasesURL, exe, version())
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	fmt.Println(msg)
	return nil
}

// update replaces the program exe, at version current, with the latest one
// published at releases. On an error the old program stays as it was.
func update(ctx context.Context, releases, exe, current string) (string, error) {
	// A build between releases may be newer than the latest release.
	if !releaseVersion.MatchString(current) {
		return "", fmt.Errorf("this docket (%s) was built from source: update it with `git pull && make install` in its clone", current)
	}

	// The checksums name every archive, so they also tell the latest version
	// without GitHub's API and its rate limit.
	sums, err := download(ctx, releases+"/latest/download/checksums.txt")
	if err != nil {
		return "", err
	}
	line := regexp.MustCompile(`(?m)^([0-9a-f]{64}) +([\w.-]+_(\d+\.\d+\.\d+)_` + runtime.GOOS + `_` + runtime.GOARCH + `\.tar\.gz)$`)
	m := line.FindSubmatch(sums)
	if m == nil {
		return "", fmt.Errorf("the latest release has no build for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	sum, file, latest := string(m[1]), string(m[2]), "v"+string(m[3])
	if latest == current {
		return "docket " + current + " is the latest version", nil
	}

	// By version, not "latest": a release published meanwhile can't mix in.
	archive, err := download(ctx, releases+"/download/"+latest+"/"+file)
	if err != nil {
		return "", err
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(archive)); got != sum {
		return "", fmt.Errorf("%s doesn't match its checksum, so it was not installed: try again", file)
	}
	if err := install(archive, exe); err != nil {
		return "", err
	}
	return "updated docket " + current + " → " + latest, nil
}

// download returns the body at url.
func download(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", url, res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxDownload))
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	return b, nil
}

// install puts the docket program in archive (a .tar.gz) in the place of exe.
func install(archive []byte, exe string) error {
	exe, err := filepath.EvalSymlinks(exe) // replace the program, not a link to it
	if err != nil {
		return err
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return fmt.Errorf("open the release: %w", err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return errors.New("the release has no docket program in it")
		}
		if err != nil {
			return fmt.Errorf("open the release: %w", err)
		}
		if h.Name == "docket" && h.Typeflag == tar.TypeReg {
			break
		}
	}

	// Written next to exe, then renamed over it: a rename is all or nothing,
	// and works while the old program runs.
	tmp, err := os.CreateTemp(filepath.Dir(exe), ".docket-update-*")
	if err != nil {
		return fmt.Errorf("can't write in %s; run the update as a user who can, or install docket in a folder of yours: %w", filepath.Dir(exe), err)
	}
	defer os.Remove(tmp.Name()) // after the rename there is nothing to remove
	_, err = io.Copy(tmp, tr)
	if err := errors.Join(err, tmp.Chmod(0o755), tmp.Sync(), tmp.Close()); err != nil {
		return fmt.Errorf("write the new docket: %w", err)
	}
	if err := os.Rename(tmp.Name(), exe); err != nil {
		return fmt.Errorf("replace %s: %w", exe, err)
	}
	return nil
}
