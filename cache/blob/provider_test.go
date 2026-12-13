package blob

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type testProvider struct {
	started, release          chan struct{}
	namespace                 string
	content                   string
	reads, writes             int
	denied, readErr, writeErr error
}

func (p *testProvider) Namespace(context.Context) (string, error) { return p.namespace, p.denied }
func (p *testProvider) Read(context.Context, string) (io.ReadCloser, bool, error) {
	p.reads++
	if p.started != nil && p.reads == 1 {
		close(p.started)
		<-p.release
	}
	if p.readErr != nil || p.content == "" {
		return nil, false, p.readErr
	}
	return io.NopCloser(strings.NewReader(p.content)), true, nil
}
func (p *testProvider) Write(_ context.Context, _ string, body io.Reader) error {
	p.writes++
	if p.writeErr != nil {
		return p.writeErr
	}
	data, err := io.ReadAll(body)
	p.content = string(data)
	return err
}

var _ = Describe("Read through blob provider", func() {
	const key = "artifact-1"
	var p *testProvider
	var c *Cache
	var opts OpenOptions
	var dir string
	BeforeEach(func() {
		dir = GinkgoT().TempDir()
		cache, err := New(dir)
		Expect(err).NotTo(HaveOccurred())
		p = &testProvider{namespace: "acme/zip"}
		c = cache.WithProvider(p)
		opts = OpenOptions{Load: func(ctx context.Context, file *os.File) error {
			_, err := file.WriteString("source")
			return err
		}}
	})
	It("writes the full validated source once and reads it back after local eviction", func(ctx SpecContext) {
		file, hit, err := c.Open(ctx, key, opts)
		Expect(err).NotTo(HaveOccurred())
		Expect(hit).To(BeFalse())
		Expect(p.content).To(Equal("source"))
		Expect(c.Delete(ctx, key, file)).To(Succeed())
		Expect(file.Close()).To(Succeed())
		for _, local := range []bool{false, true} {
			f, hit, err := c.Open(ctx, key, OpenOptions{})
			Expect(err).NotTo(HaveOccurred())
			Expect(hit).To(Equal(local))
			Expect(io.ReadAll(f)).To(Equal([]byte("source")))
			Expect(f.Close()).To(Succeed())
		}
		Expect([]int{p.reads, p.writes}).To(Equal([]int{2, 1}))
	})
	It("isolates namespaces for local hits, fills and deletes", func(ctx SpecContext) {
		p.content = "private"
		f, _, err := c.Open(ctx, key, opts)
		Expect(err).NotTo(HaveOccurred())
		Expect(f.Close()).To(Succeed())
		other := c.WithProvider(&testProvider{namespace: "other/zip"})
		_, _, err = other.Open(ctx, key, OpenOptions{})
		Expect(err).To(MatchError(fs.ErrNotExist))
		Expect(other.Delete(ctx, key, nil)).To(Succeed())
		f, hit, err := c.Open(ctx, key, opts)
		Expect(err).NotTo(HaveOccurred())
		Expect(hit).To(BeTrue())
		Expect(io.ReadAll(f)).To(Equal([]byte("private")))
		Expect(f.Close()).To(Succeed())
		p.denied = errors.New("tenant not authorized")
		_, _, err = c.Open(ctx, key, opts)
		Expect(err).To(MatchError(p.denied))
	})
	It("separates arbitrary local keys from authorized provider names", func(ctx SpecContext) {
		p.content = "private"
		file, _, err := c.Open(ctx, key, opts)
		Expect(err).NotTo(HaveOccurred())
		Expect(file.Close()).To(Succeed())
		plain, err := New(dir)
		Expect(err).NotTo(HaveOccurred())
		_, _, err = plain.Open(ctx, "provider:8:acme/zip:"+key, OpenOptions{})
		Expect(err).To(MatchError(fs.ErrNotExist))
	})
	It("lets a source loader fill after a concurrent provider-only miss", func(ctx SpecContext) {
		p.started, p.release = make(chan struct{}), make(chan struct{})
		first := openAsync(ctx, c, key, nil)
		Eventually(p.started).Should(BeClosed())
		second := openAsync(ctx, c, key, opts.Load)
		name, err := c.filename(ctx, key)
		Expect(err).NotTo(HaveOccurred())
		Eventually(func() int {
			fills.Lock()
			defer fills.Unlock()
			return fills.byPath[filepath.Join(c.dir, name)].waiters
		}).Should(Equal(2))
		close(p.release)
		Eventually(first).Should(Receive(HaveField("Err", MatchError(fs.ErrNotExist))))
		var got response
		Eventually(second).Should(Receive(&got))
		Expect(got.Err).NotTo(HaveOccurred())
		Expect(got.File.Close()).To(Succeed())
		Expect(p.content).To(Equal("source"))
	})
	It("replaces damaged provider content with a shorter validated object", func(ctx SpecContext) {
		p.content = "corrupted bytes"
		damaged := errors.New("bad checksum")
		opts.IsCorrupt = func(err error) bool { return errors.Is(err, damaged) }
		opts.Validate = func(f *os.File) error {
			data, err := io.ReadAll(f)
			if err != nil {
				return err
			}
			if string(data) != "source" {
				return damaged
			}
			return nil
		}
		f, _, err := c.Open(ctx, key, opts)
		Expect(err).NotTo(HaveOccurred())
		Expect(f.Close()).To(Succeed())
		Expect(p.content).To(Equal("source"))
		Expect(p.writes).To(Equal(1))
	})
	DescribeTable("never publishes invalid data or masks a provider error", func(ctx SpecContext, which string) {
		fail := errors.New("failure")
		switch which {
		case "read":
			p.readErr = fail
		case "write":
			p.writeErr = fail
		case "invalid provider", "invalid source":
			if which == "invalid provider" {
				p.content = "invalid"
			}
			opts.Validate = func(*os.File) error { return fail }
		}
		_, _, err := c.Open(ctx, key, opts)
		Expect(err).To(MatchError(fail))
		Expect(os.ReadDir(dir)).To(BeEmpty())
		if which != "write" {
			Expect(p.writes).To(BeZero())
		}
	}, Entry("read", "read"), Entry("write", "write"), Entry("invalid provider", "invalid provider"), Entry("invalid source", "invalid source"))
})
