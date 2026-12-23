package rasl

import (
	"context"
	"crypto/sha256"
	"hash"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/hyphacoop/go-dasl/cid"
	"lukechampine.com/blake3"
)

// hasCidPath reports whether the request path looks like a RASL request for a DASL CID.
// The CID is not fully validated.
func hasCidPath(r *http.Request) bool {
	// The start of a CID string depends on the codec
	return strings.HasPrefix(r.URL.Path, "/.well-known/rasl/bafkr") || // Raw
		strings.HasPrefix(r.URL.Path, "/.well-known/rasl/bafyr") // DRISL
}

// RedirectHandler takes RASL requests and redirects them based on the map.
//
// redirects is a map of CIDs to redirect URLs or paths.
// Redirects can be relative, but should at least start from the root ("/...")
// for safety.
//
// The redirects map can't be safely modified after being passed to this function.
func RedirectHandler(redirects map[string]string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !hasCidPath(r) {
			http.NotFound(w, r)
			return
		}
		cidStr := r.URL.Path[len("/.well-known/rasl/"):]
		// Could do further validation on the CID but tbh it's up to the caller to provide
		// valid CID strings
		redir, ok := redirects[cidStr]
		if !ok {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, redir, http.StatusTemporaryRedirect)
	})
}

// FuncHandler takes RASL requests and returns the data provided by a custom function.
// You can use this to easily create more complex CID -> data mappings, for example retrieving
// from some custom storage system.
//
// The function can return (nil, nil) to indicate the CID is not available and this is expected.
// This will result in status code 404.
// Otherwise, errors are returned over HTTP with status code 500.
//
// If reading fails after some data has been sent, the handler panics with http.ErrAbortHandler
// to abort the connection, so that the client doesn't mistake it for a complete response.
//
// If the returned io.Reader also implements Close, it will always be closed, even if
// sending the data fails partway.
// This makes returning files and other Closers safe, although note errors when closing
// cannot be handled.
//
// It is up to the caller to validate that the data returned actually matches the hash digest
// of the CID it's in response to.
func FuncHandler(f func(cid.Cid) (io.Reader, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !hasCidPath(r) {
			http.NotFound(w, r)
			return
		}
		c, err := cid.NewCidFromString(r.URL.Path[len("/.well-known/rasl/"):])
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		reader, err := f(c)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if reader == nil {
			http.NotFound(w, r)
			return
		}
		if closer, ok := reader.(io.Closer); ok {
			defer closer.Close()
		}

		// Spec requires forcing this to prevent smuggling extra info
		w.Header().Add("Content-Type", "application/octet-stream")

		if n, err := io.Copy(w, reader); err != nil {
			if n > 0 {
				// The 200 status can't be changed anymore, so abort the connection.
				// Otherwise the client would see a complete response.
				panic(http.ErrAbortHandler)
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	})
}

// CidDirectoryHandler takes RASL requests and opens a file on disk with the relevant CID as its name.
// This is just a wrapper around the existing http.FileServer, with correct path and CID checking.
//
// This is useful if you already have a storage system that is just files with CID names
// stored in a single directory.
//
// File contents are not validated.
//
// CIDs in requests are validated, so if this directory contains other files without CID names,
// these will not be retrieved. Directories are not descended into.
func CidDirectoryHandler(dir string) http.Handler {
	dirHandler := http.StripPrefix("/.well-known/rasl/", http.FileServer(http.Dir(dir)))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !hasCidPath(r) {
			http.NotFound(w, r)
			return
		}
		cidStr := r.URL.Path[len("/.well-known/rasl/"):]
		// Validate CID
		if _, err := cid.NewCidFromString(cidStr); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		w.Header().Add("Content-Type", "application/octet-stream")
		dirHandler.ServeHTTP(w, r)
	})
}

// DirectoryHandler recursively hashes all the files in a directory so they can be requested by CID over RASL.
// If the hash digest matches, that file will be opened and written back to the client.
//
// Directory hashing only occurs once when this function is called. Files are assumed to be static,
// and edits are not tracked. Altering the directory while this function is hashing it can cause errors.
//
// Files are read in parallel. An error is returned if there is any issue reading files
// in the initial hashing period.
//
// Set hashBlake3 to true to also hash every file with BLAKE3, not just SHA-256.
func DirectoryHandler(dir string, hashBlake3 bool) (http.Handler, error) {
	// Initial hashing
	// Have worker pool iterate over path channel
	// Inspired by: https://github.com/makew0rld/merkdir/blob/f69ec2d2218689a423d548f56aabd8514ec49591/commands.go#L34
	// Which I give myself permission to reuse under the license in this repo

	var wg sync.WaitGroup
	pathCh := make(chan string)

	type ret struct {
		digestBlake3 []byte
		digestSha256 []byte
		path         string
	}
	retCh := make(chan ret, 16)
	// The first error is stored as the cancellation cause, and stops all goroutines
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)

	// Launch workers, waiting for paths
	for i := 0; i < runtime.NumCPU(); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					// Cancelled
					return
				case path, ok := <-pathCh:
					if !ok {
						// No more paths
						return
					}

					f, err := os.Open(filepath.Join(dir, path))
					if err != nil {
						cancel(err)
						return
					}
					// Close f manually so that files aren't left open while the loop runs
					// Otherwise the max open file limit will be hit for large dirs on at
					// least some OSes like macOS.

					// Calculate data
					var w io.Writer
					hasherSha256 := sha256.New()
					var hasherBlake3 hash.Hash
					if hashBlake3 {
						hasherBlake3 = blake3.New(cid.HashSize, nil)
						w = io.MultiWriter(hasherSha256, hasherBlake3)
					} else {
						w = hasherSha256
					}
					_, err = io.Copy(w, f)
					if err != nil {
						f.Close()
						cancel(err)
						return
					}
					err = f.Close()
					if err != nil {
						cancel(err)
						return
					}

					// Return data
					r := ret{
						digestSha256: hasherSha256.Sum(nil),
						path:         path,
					}
					if hashBlake3 {
						r.digestBlake3 = hasherBlake3.Sum(nil)
					}
					select {
					case retCh <- r:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
	}

	// Distribute file paths to workers
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(pathCh)
		fs.WalkDir(os.DirFS(dir), ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				cancel(err)
				return err // Stop
			}
			if d.IsDir() {
				return nil
			}
			if d.Type() != 0 {
				// Some sort of special file
				return nil
			}
			select {
			case pathCh <- path:
				return nil
			case <-ctx.Done():
				return fs.SkipAll
			}
		})
	}()

	// No more results can be sent once all goroutines are done
	go func() {
		wg.Wait()
		close(retCh)
	}()

	// Process worker results
	cidPaths := make(map[string]string)
	for r := range retCh {
		c, _ := cid.NewCidFromInfo(cid.CodecRaw, cid.HashTypeSha256, [32]byte(r.digestSha256))
		cidPaths[c.String()] = r.path
		if hashBlake3 {
			c, _ := cid.NewCidFromInfo(cid.CodecRaw, cid.HashTypeBlake3, [32]byte(r.digestBlake3))
			cidPaths[c.String()] = r.path
		}
	}
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}

	// Create handler
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		// Only raw CIDs are created above
		if !strings.HasPrefix(r.URL.Path, "/.well-known/rasl/bafkr") {
			http.NotFound(w, r)
			return
		}
		cidStr := r.URL.Path[len("/.well-known/rasl/"):]

		path, ok := cidPaths[cidStr]
		if !ok {
			http.NotFound(w, r)
			return
		}

		w.Header().Add("Content-Type", "application/octet-stream")
		http.ServeFile(w, r, filepath.Join(dir, path))
	}), nil
}
