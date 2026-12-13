package blob

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestBlob(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Filesystem Blob Cache")
}

type response struct {
	File *os.File
	Hit  bool
	Err  error
}

func openAsync(ctx context.Context, c *Cache, key string, load func(context.Context, *os.File) error) <-chan response {
	done := make(chan response, 1)
	go func() {
		file, hit, err := c.Open(ctx, key, OpenOptions{Load: load})
		done <- response{File: file, Hit: hit, Err: err}
	}()
	return done
}

func readNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names, nil
}

var _ = Describe("Filesystem blob cache", func() {
	const key = "../../org/repo/artifacts/archive.zip"
	const contents = "example archive bytes"
	loadText := func(_ context.Context, file *os.File) error {
		_, err := file.WriteString(contents)
		return err
	}
	var dir string
	var c *Cache
	BeforeEach(func() {
		dir = GinkgoT().TempDir()
		var err error
		c, err = New(dir)
		Expect(err).NotTo(HaveOccurred())
	})

	It("publishes a private hashed file and returns independent read handles", func(ctx SpecContext) {
		first, hit, err := c.Open(ctx, key, OpenOptions{Load: func(ctx context.Context, file *os.File) error {
			if err := loadText(ctx, file); err != nil {
				return err
			}
			buf := make([]byte, len(contents))
			_, err := file.ReadAt(buf, 0)
			if err == nil && string(buf) != contents {
				return errors.New("blob loader could not read its own bytes")
			}
			return err
		}})
		Expect(err).NotTo(HaveOccurred())
		Expect(hit).To(BeFalse())
		DeferCleanup(first.Close)
		second, hit, err := c.Open(ctx, key, OpenOptions{})
		Expect(err).NotTo(HaveOccurred())
		Expect(hit).To(BeTrue())
		DeferCleanup(second.Close)
		Expect(io.ReadAll(first)).To(Equal([]byte(contents)))
		Expect(io.ReadAll(second)).To(Equal([]byte(contents)))
		info, err := second.Stat()
		Expect(err).NotTo(HaveOccurred())
		Expect(info.Mode().Perm()).To(Equal(os.FileMode(0o600)))
		Expect(readNames(dir)).To(Equal([]string{blobName("", key)}))
	})

	It("coalesces fills across cache instances while allowing one caller to cancel", func(ctx SpecContext) {
		alias := filepath.Join(GinkgoT().TempDir(), "alias")
		Expect(os.Symlink(dir, alias)).To(Succeed())
		other, err := New(alias)
		Expect(err).NotTo(HaveOccurred())
		var calls atomic.Int32
		started, release := make(chan struct{}), make(chan struct{})
		load := func(ctx context.Context, file *os.File) error {
			if calls.Add(1) == 1 {
				close(started)
			}
			select {
			case <-release:
				return loadText(ctx, file)
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		firstCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		first := openAsync(firstCtx, c, key, load)
		Eventually(started).Should(BeClosed())
		second := openAsync(ctx, other, key, load)
		Eventually(func() int {
			fills.Lock()
			defer fills.Unlock()
			return fills.byPath[filepath.Join(c.dir, blobName("", key))].waiters
		}).Should(Equal(2))
		cancel()
		Eventually(first).Should(Receive(HaveField("Err", MatchError(context.Canceled))))
		close(release)
		var got response
		Eventually(second).Should(Receive(&got))
		Expect(got.Err).NotTo(HaveOccurred())
		Expect(got.Hit).To(BeTrue())
		DeferCleanup(got.File.Close)
		Expect(io.ReadAll(got.File)).To(Equal([]byte(contents)))
		Expect(calls.Load()).To(Equal(int32(1)))
	})

	It("cancels and cleans the temp file when the last waiting caller leaves", func(ctx SpecContext) {
		started, canceled := make(chan struct{}), make(chan struct{})
		req, cancel := context.WithCancel(ctx)
		defer cancel()
		done := openAsync(req, c, key, func(ctx context.Context, file *os.File) error {
			if err := loadText(ctx, file); err != nil {
				return err
			}
			close(started)
			<-ctx.Done()
			close(canceled)
			return ctx.Err()
		})
		Eventually(started).Should(BeClosed())
		Expect(os.Stat(filepath.Join(dir, blobName("", key)))).Error().To(MatchError(fs.ErrNotExist))
		cancel()
		Eventually(done).Should(Receive(HaveField("Err", MatchError(context.Canceled))))
		Eventually(canceled).Should(BeClosed())
		Eventually(func() []os.DirEntry {
			entries, _ := os.ReadDir(dir)
			return entries
		}).Should(BeEmpty())
		file, hit, err := c.Open(ctx, key, OpenOptions{Load: loadText})
		Expect(err).NotTo(HaveOccurred())
		Expect(hit).To(BeFalse())
		DeferCleanup(file.Close)
	})

	It("leaves no file behind after a failed loader", func(ctx SpecContext) {
		failure := errors.New("archive could not be validated")
		_, _, err := c.Open(ctx, key, OpenOptions{Load: func(ctx context.Context, file *os.File) error {
			if err := loadText(ctx, file); err != nil {
				return err
			}
			return failure
		}})
		Expect(err).To(MatchError(failure))
		Expect(os.ReadDir(dir)).To(BeEmpty())
		_, _, err = c.Open(ctx, key, OpenOptions{})
		Expect(err).To(MatchError(fs.ErrNotExist))
	})

	It("does not publish a fill invalidated by Delete", func(ctx SpecContext) {
		started, release := make(chan struct{}), make(chan struct{})
		done := openAsync(ctx, c, key, func(ctx context.Context, file *os.File) error {
			close(started)
			<-release
			return loadText(ctx, file)
		})
		Eventually(started).Should(BeClosed())
		Expect(c.Delete(ctx, key, nil)).To(Succeed())
		close(release)
		Eventually(done).Should(Receive(HaveField("Err", MatchError(fs.ErrNotExist))))
		Eventually(func() []os.DirEntry {
			entries, _ := os.ReadDir(dir)
			return entries
		}).Should(BeEmpty())
	})

	It("leaves a replacement in place when deleting an older handle", func(ctx SpecContext) {
		old, _, err := c.Open(ctx, key, OpenOptions{Load: loadText})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(old.Close)
		Expect(c.Delete(ctx, key, old)).To(Succeed())

		const replacement = "new archive bytes"
		newer, _, err := c.Open(ctx, key, OpenOptions{Load: func(_ context.Context, file *os.File) error {
			_, err := file.WriteString(replacement)
			return err
		}})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(newer.Close)
		Expect(c.Delete(ctx, key, old)).To(Succeed())
		reopened, hit, err := c.Open(ctx, key, OpenOptions{})
		Expect(err).NotTo(HaveOccurred())
		Expect(hit).To(BeTrue())
		DeferCleanup(reopened.Close)
		Expect(io.ReadAll(reopened)).To(Equal([]byte(replacement)))
	})

	It("rejects a symlink in place of a cached file", func(ctx SpecContext) {
		outside := filepath.Join(GinkgoT().TempDir(), "outside")
		Expect(os.WriteFile(outside, []byte(contents), 0o600)).To(Succeed())
		Expect(os.Symlink(outside, filepath.Join(dir, blobName("", key)))).To(Succeed())
		_, _, err := c.Open(ctx, key, OpenOptions{Load: loadText})
		Expect(err).To(HaveOccurred())
		Expect(os.ReadFile(outside)).To(Equal([]byte(contents)))
	})

	It("rejects a cache directory writable by other users", func() {
		Expect(os.Chmod(dir, 0o777)).To(Succeed())
		_, err := New(dir)
		Expect(err).To(MatchError(ContainSubstring("must be private to its writer")))
	})

	It("prunes older cache entries and leaves unrelated files and open handles intact", func(ctx SpecContext) {
		const recent = "recent"
		old, _, err := c.Open(ctx, key, OpenOptions{Load: loadText})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(old.Close)
		newer, _, err := c.Open(ctx, recent, OpenOptions{Load: loadText})
		Expect(err).NotTo(HaveOccurred())
		Expect(newer.Close()).To(Succeed())
		cutoff := time.Now().Add(-time.Hour)
		past := cutoff.Add(-time.Hour)
		other := filepath.Join(dir, "unrelated")
		Expect(os.WriteFile(other, []byte(contents), 0o600)).To(Succeed())
		Expect(os.Chtimes(other, past, past)).To(Succeed())
		Expect(os.Chtimes(filepath.Join(dir, blobName("", key)), past, past)).To(Succeed())
		Expect(c.Prune(ctx, cutoff)).To(Succeed())
		Expect(readNames(dir)).To(ConsistOf("unrelated", blobName("", recent)))
		Expect(io.ReadAll(old)).To(Equal([]byte(contents)))
	})
})
