package rasl_test

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/hyphacoop/go-dasl/cid"
	"github.com/hyphacoop/go-dasl/rasl"
)

func TestDirectoryHandler_ServesEveryFile(t *testing.T) {
	dir := t.TempDir()
	var cids []string
	for i := range 20 {
		data := fmt.Appendf(nil, "file %d", i)
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprint(i)), data, 0o644); err != nil {
			t.Fatal(err)
		}
		cids = append(cids, cid.HashBytes(data).String())
	}

	// Build repeatedly, since missing files would depend on goroutine scheduling
	for range 200 {
		handler, err := rasl.DirectoryHandler(dir, false)
		if err != nil {
			t.Fatal(err)
		}
		for i, c := range cids {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest("GET", "/.well-known/rasl/"+c, nil))
			if w.Code != http.StatusOK {
				t.Fatalf("file %d: got status %d, want 200", i, w.Code)
			}
		}
	}
}

func TestDirectoryHandler_ErrorDoesNotLeakGoroutines(t *testing.T) {
	dir := t.TempDir()
	for i := range 500 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%03d", i)), []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Walked first, so that many paths are left when the error occurs
	unreadable := filepath.Join(dir, "000")
	if err := os.Chmod(unreadable, 0); err != nil {
		t.Fatal(err)
	}
	if f, err := os.Open(unreadable); err == nil {
		f.Close()
		t.Skip("file permissions are not enforced for this user or OS")
	}

	before := runtime.NumGoroutine()
	for range 20 {
		if _, err := rasl.DirectoryHandler(dir, false); !errors.Is(err, fs.ErrPermission) {
			t.Fatalf("got error %v, want permission error", err)
		}
	}

	// Allow goroutines that are already exiting to finish
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > before {
		t.Fatalf("goroutines leaked: %d before, %d after", before, after)
	}
}
