package extractors

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OldBeLight/lux/request"
)

type libraryExtractor struct {
	serverURL string
}

func TestExtractWithRequestOptionsUsesContext(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("request reached server after context was canceled")
	}))
	defer server.Close()

	Register("context-example", libraryExtractor{serverURL: server.URL})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := ExtractWithRequestOptions("http://context-example.com/watch", Options{}, request.Options{
		RetryTimes: 1,
		Context:    ctx,
	})
	if err == nil {
		t.Fatal("ExtractWithRequestOptions() error = nil, want canceled context error")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ExtractWithRequestOptions() error = %v, want context.Canceled", err)
	}
}

func (e libraryExtractor) Extract(u string, option Options) ([]*Data, error) {
	body, err := request.Get(e.serverURL, u, nil)
	if err != nil {
		return nil, err
	}
	return []*Data{{
		URL:   u,
		Site:  body,
		Title: "library",
		Type:  DataTypeVideo,
		Streams: map[string]*Stream{
			"default": {
				Parts: []*Part{{URL: e.serverURL, Size: 1, Ext: "mp4"}},
			},
		},
	}}, nil
}

func TestExtractWithRequestOptionsScopesRequestOptions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "library-agent" {
			t.Fatalf("User-Agent = %q, want library-agent", r.Header.Get("User-Agent"))
		}
		if cookie, err := r.Cookie("session"); err != nil || cookie.Value != "abc" {
			t.Fatalf("cookie = %#v, %v; want session=abc", cookie, err)
		}
		_, _ = w.Write([]byte("library-site"))
	}))
	defer server.Close()

	Register("example", libraryExtractor{serverURL: server.URL})
	videos, err := ExtractWithRequestOptions("http://example.com/watch", Options{}, request.Options{
		RetryTimes: 1,
		Cookie:     "session=abc",
		UserAgent:  "library-agent",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(videos) != 1 || videos[0].Site != "library-site" {
		t.Fatalf("videos = %#v", videos)
	}
}

func TestLibraryExtractorsDoNotBypassInvocationContextForHTTP(t *testing.T) {
	err := filepath.Walk(".", func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() || strings.HasSuffix(path, "_test.go") || filepath.Ext(path) != ".go" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		source := string(raw)
		for _, forbidden := range []string{
			"http.Get(",
			"http.NewRequest(",
			".GetVideo(",
			".GetPlaylist(",
			".VideoFromPlaylistEntry(",
		} {
			if strings.Contains(source, forbidden) {
				t.Errorf("%s bypasses invocation context with %q", path, forbidden)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
