package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// releaseArchive is a .tar.gz as goreleaser makes it, with body as the binary.
func releaseArchive(t *testing.T, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range [][2]string{{"README.md", "read me"}, {"docket", body}} {
		if err := tw.WriteHeader(&tar.Header{Name: f[0], Mode: 0o755, Size: int64(len(f[1]))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(f[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUpdate(t *testing.T) {
	archive := releaseArchive(t, "new")
	sum := fmt.Sprintf("%x", sha256.Sum256(archive))
	here := runtime.GOOS + "_" + runtime.GOARCH
	for _, tc := range []struct {
		name, current, sum, platform string
		want, wantErr, binary        string
	}{
		{"new release", "v0.6.0", sum, here, "updated docket v0.6.0 → v0.7.0", "", "new"},
		{"already latest", "v0.7.0", sum, here, "v0.7.0 is the latest version", "", "old"},
		{"damaged download", "v0.6.0", strings.Repeat("0", 64), here, "", "checksum", "old"},
		{"no build for this platform", "v0.6.0", sum, "plan9_mips", "", "no build for", "old"},
		{"built between releases", "v0.5.1-0.20261221092807-afe174724e4e", sum, here, "", "make install", "old"},
		{"release with local changes", "v0.6.0+dirty", sum, here, "", "make install", "old"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := "docket-tui_0.7.0_" + tc.platform + ".tar.gz"
			mux := http.NewServeMux()
			mux.HandleFunc("/latest/download/checksums.txt", func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprintf(w, "%s  docket-tui_0.7.0_other_cpu.tar.gz\n%s  %s\n", strings.Repeat("1", 64), tc.sum, file)
			})
			mux.HandleFunc("/download/v0.7.0/"+file, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write(archive)
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()

			// Reached through a link: the program is replaced, not the link.
			dir := t.TempDir()
			exe, link := filepath.Join(dir, "docket"), filepath.Join(t.TempDir(), "docket")
			if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(exe, link); err != nil {
				t.Fatal(err)
			}

			got, err := update(t.Context(), srv.URL, link, tc.current)
			if tc.wantErr == "" && err != nil {
				t.Fatal(err)
			}
			if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Errorf("error %v, want one with %q", err, tc.wantErr)
			}
			if !strings.Contains(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			if b, _ := os.ReadFile(exe); string(b) != tc.binary {
				t.Errorf("binary is %q, want %q", b, tc.binary)
			}
			if fi, err := os.Stat(exe); err != nil || fi.Mode().Perm() != 0o755 {
				t.Errorf("binary mode: %v, %v", fi, err)
			}
			if files, _ := os.ReadDir(dir); len(files) != 1 {
				t.Errorf("files left behind: %v", files)
			}
		})
	}
}
