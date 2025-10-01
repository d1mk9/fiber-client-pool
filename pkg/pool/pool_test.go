package pool

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"fiberclientpool/pkg/config"
)

func startTS(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	mux := http.NewServeMux()

	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	})

	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Echo-Len", string([]byte{byte(len(b))}))
		_, _ = w.Write(b)
	})

	srv := httptest.NewServer(mux)
	return srv, srv.URL
}

func TestPool_BasicGET(t *testing.T) {
	srv, base := startTS(t)
	defer srv.Close()

	p := New(config.Config{SizePool: 4})
	defer p.Close()

	res, err := p.R().Get(base + "/ok")
	if err != nil {
		t.Fatalf("GET error: %v", err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", res.StatusCode)
	}
	if string(res.Body) != "ok" {
		t.Fatalf("unexpected body: %q", string(res.Body))
	}
}

func TestPool_ParallelRequests_NoPanic_NoErrors(t *testing.T) {
	srv, base := startTS(t)
	defer srv.Close()

	p := New(config.Config{SizePool: 8})
	defer p.Close()

	const N = 300
	var wg sync.WaitGroup
	wg.Add(N)

	errCh := make(chan error, N)

	for i := 0; i < N; i++ {
		go func() {
			defer wg.Done()
			res, err := p.R().Get(base + "/ok")
			if err != nil {
				errCh <- err
				return
			}
			if res.StatusCode != http.StatusOK || string(res.Body) != "ok" {
				errCh <- err
			}
		}()
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		if err != nil {
			t.Fatalf("parallel request failed: %v", err)
		}
	}
}

func TestPool_UsesDefaultSize_WhenZero(t *testing.T) {
	srv, base := startTS(t)
	defer srv.Close()

	p := New(config.Config{SizePool: 0})
	defer p.Close()

	for i := 0; i < 10; i++ {
		res, err := p.R().Get(base + "/ok")
		if err != nil {
			t.Fatalf("GET error on i=%d: %v", i, err)
		}
		if res.StatusCode != http.StatusOK {
			t.Fatalf("want 200, got %d", res.StatusCode)
		}
	}
}

func TestPool_Close_IsIdempotent(t *testing.T) {
	p := New(config.Config{SizePool: 3})

	if err := p.Close(); err != nil {
		t.Fatalf("first Close error: %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatalf("second Close error: %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatalf("third Close error: %v", err)
	}
}

func TestPool_Interface_FluentLikeResty(t *testing.T) {
	srv, base := startTS(t)
	defer srv.Close()

	p := New(config.Config{SizePool: 2})
	defer p.Close()

	res, err := p.R().
		EnableTrace().
		Get(base + "/ok")
	if err != nil {
		t.Fatalf("GET error: %v", err)
	}
	if res.Request.TraceInfo().Start.IsZero() {
		t.Fatalf("trace was not populated")
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", res.StatusCode)
	}
}
