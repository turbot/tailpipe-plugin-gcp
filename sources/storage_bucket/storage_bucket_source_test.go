package storage_bucket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"cloud.google.com/go/storage"
	"google.golang.org/api/option"

	"github.com/turbot/tailpipe-plugin-sdk/types"
)

const testObjectBody = `{"logName":"projects/p/logs/l"}`

// fakeBucket serves every object read with the same body and records each requested path,
// so a test can tell whether DownloadArtifact read the object at all.
type fakeBucket struct {
	mu    sync.Mutex
	reads []string
}

func (f *fakeBucket) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.reads = append(f.reads, r.URL.EscapedPath())
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Goog-Generation", "1")
	_, _ = w.Write([]byte(testObjectBody))
}

func (f *fakeBucket) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reads)
}

// newTestSource returns a source whose client talks to a local fake bucket and whose temp dir
// sits two levels below root, so a name with dot-dot segments can reach a sibling of it.
func newTestSource(t *testing.T) (*GcpStorageBucketSource, *fakeBucket, string) {
	t.Helper()

	fake := &fakeBucket{}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)

	client, err := storage.NewClient(context.Background(),
		option.WithEndpoint(srv.URL+"/storage/v1/"),
		option.WithoutAuthentication(),
		option.WithHTTPClient(srv.Client()),
	)
	if err != nil {
		t.Fatalf("creating storage client: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	root := t.TempDir()
	tempDir := filepath.Join(root, "collection", "artifacts")
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		t.Fatalf("creating temp dir: %v", err)
	}

	s := &GcpStorageBucketSource{client: client}
	s.Config = &GcpStorageBucketSourceConfig{Bucket: "logs-bucket"}
	s.TempDir = tempDir
	return s, fake, root
}

// filesOutside lists every file and directory under root that is not the temp dir or inside it.
func filesOutside(t *testing.T, root, tempDir string) []string {
	t.Helper()
	var outside []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == root {
			return nil
		}
		rel, err := filepath.Rel(tempDir, p)
		if err != nil {
			return err
		}
		// the temp dir's own parents are expected; anything else outside it is not
		if strings.HasPrefix(tempDir, p+string(filepath.Separator)) {
			return nil
		}
		if rel != "." && !filepath.IsLocal(rel) {
			outside = append(outside, p)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking %s: %v", root, err)
	}
	return outside
}

// An object whose name climbs out of the temp dir with dot-dot segments, as a bucket writer can
// upload and a wildcard file_layout accepts, is refused: nothing is read or written outside.
func TestDownloadArtifact_RefusesObjectNameOutsideTempDir(t *testing.T) {
	names := []string{
		"../../planted/config.json",
		"../outside.json",
		"logs/../../../planted/deep.json",
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			s, fake, root := newTestSource(t)

			err := s.DownloadArtifact(context.Background(), &types.ArtifactInfo{Name: name})
			if err == nil {
				t.Fatalf("DownloadArtifact(%q) returned no error", name)
			}
			if !strings.Contains(err.Error(), "not inside the collection temp dir") {
				t.Errorf("DownloadArtifact(%q) error = %v, want the refusal", name, err)
			}
			if got := filesOutside(t, root, s.TempDir); len(got) > 0 {
				t.Errorf("DownloadArtifact(%q) wrote outside the temp dir: %v", name, got)
			}
			if n := fake.readCount(); n != 0 {
				t.Errorf("DownloadArtifact(%q) read the object %d time(s), want none", name, n)
			}
		})
	}
}

// An ordinary object name is still downloaded, into the temp dir under its own name.
func TestDownloadArtifact_WritesObjectInsideTempDir(t *testing.T) {
	names := map[string]string{
		"cloudaudit.googleapis.com/activity/2025/06/06/00:00:00_00:59:59_S0.json": "cloudaudit.googleapis.com/activity/2025/06/06/00:00:00_00:59:59_S0.json",
		// a leading slash or an inner dot-dot that stays inside is still a local path
		"/flat/2025-06-06.json":           "flat/2025-06-06.json",
		"logs/archive/../2025-06-06.json": "logs/2025-06-06.json",
	}
	for name, want := range names {
		t.Run(name, func(t *testing.T) {
			s, fake, root := newTestSource(t)

			// OnArtifactDownloaded fails for want of a running collection; the download itself is what is tested
			err := s.DownloadArtifact(context.Background(), &types.ArtifactInfo{Name: name})
			if err != nil && strings.Contains(err.Error(), "not inside the collection temp dir") {
				t.Fatalf("DownloadArtifact(%q) refused a local name: %v", name, err)
			}

			got, readErr := os.ReadFile(filepath.Join(s.TempDir, filepath.FromSlash(want)))
			if readErr != nil {
				t.Fatalf("DownloadArtifact(%q) did not write %s: %v", name, want, readErr)
			}
			if string(got) != testObjectBody {
				t.Errorf("DownloadArtifact(%q) wrote %q, want %q", name, got, testObjectBody)
			}
			if n := fake.readCount(); n != 1 {
				t.Errorf("DownloadArtifact(%q) read the object %d time(s), want 1", name, n)
			}
			if outside := filesOutside(t, root, s.TempDir); len(outside) > 0 {
				t.Errorf("DownloadArtifact(%q) wrote outside the temp dir: %v", name, outside)
			}
		})
	}
}
