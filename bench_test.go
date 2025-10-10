package pkg

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"fiberclientpool/pkg/client"
	"fiberclientpool/pkg/config"
	"fiberclientpool/pkg/pool"

	"github.com/go-resty/resty/v2"
)

func benchServerSmallLarge(t testing.TB) (*httptest.Server, string) {
	t.Helper()
	mux := http.NewServeMux()

	mux.HandleFunc("/small", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true,"msg":"hello","arr":[1,2,3,4,5],"meta":{"a":1,"b":2}}`))
	})

	mux.HandleFunc("/large", func(w http.ResponseWriter, r *http.Request) {
		b := bytes.Repeat([]byte("x"), 2*1024*1024) // 2 MiB
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(b)
	})

	srv := httptest.NewServer(mux)
	return srv, srv.URL
}

func benchServerLarge(t testing.TB, size int) (*httptest.Server, string) {
	t.Helper()
	h := http.NewServeMux()
	payload := bytes.Repeat([]byte("x"), size)
	h.HandleFunc("/large", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	})
	srv := httptest.NewServer(h)
	return srv, srv.URL
}

func benchServerSlow(t testing.TB, delay time.Duration) (*httptest.Server, string) {
	t.Helper()
	h := http.NewServeMux()
	h.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(delay)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	srv := httptest.NewServer(h)
	return srv, srv.URL
}

func benchServerRetry(t testing.TB, fails int32) (*httptest.Server, string) {
	t.Helper()
	var attempts int32
	h := http.NewServeMux()
	h.HandleFunc("/retry", func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n <= fails {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	srv := httptest.NewServer(h)
	return srv, srv.URL
}

func benchServerEcho(t testing.TB, first500 bool) (*httptest.Server, string, *int32) {
	t.Helper()
	var n int32
	h := http.NewServeMux()
	h.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		if first500 && atomic.AddInt32(&n, 1) == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(b)
	})
	srv := httptest.NewServer(h)
	return srv, srv.URL, &n
}

func newFiberClient() *client.Client {
	cfg := config.DefaultConfig()
	cfg.MaxResponseSize = 0
	return client.New(cfg)
}

func newFiberPool(size int) *pool.ClientPool {
	cfg := config.DefaultConfig()
	cfg.SizePool = size
	cfg.MaxResponseSize = 0
	return pool.New(cfg)
}

func newResty() *resty.Client {
	rc := resty.New()
	rc.SetTimeout(30 * time.Second)
	return rc
}

func benchRestyGET(b *testing.B, base, path string) {
	rc := newResty()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := rc.R().Get(base + path)
		if err != nil {
			b.Fatalf("resty GET error: %v", err)
		}
		_ = len(res.Body())
	}
}

func benchFiberGET(b *testing.B, base, path string) {
	fc := newFiberClient()
	defer fc.Close()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := fc.R().Get(base + path)
		if err != nil {
			b.Fatalf("fiber GET error: %v", err)
		}
		_ = len(res.Body)
	}
}

func benchPoolGET(b *testing.B, base, path string, size int) {
	p := newFiberPool(size)
	defer p.Close()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := p.R().Get(base + path)
		if err != nil {
			b.Fatalf("pool GET error: %v", err)
		}
		_ = len(res.Body)
	}
}

func BenchmarkClients_Small(b *testing.B) {
	srv, base := benchServerSmallLarge(b)
	defer srv.Close()

	b.Run("resty/small", func(b *testing.B) { benchRestyGET(b, base, "/small") })
	b.Run("fiber/small", func(b *testing.B) { benchFiberGET(b, base, "/small") })
}

func BenchmarkClients_Large(b *testing.B) {
	srv, base := benchServerSmallLarge(b)
	defer srv.Close()

	b.SetBytes(2 * 1024 * 1024)
	b.Run("resty/large", func(b *testing.B) { benchRestyGET(b, base, "/large") })
	b.Run("fiber/large", func(b *testing.B) { benchFiberGET(b, base, "/large") })
}

func BenchmarkClients_StreamLarge(b *testing.B) {
	const size = 8 << 20 // 8 MiB
	srv, base := benchServerLarge(b, size)
	defer srv.Close()

	b.SetBytes(size)

	b.Run("resty/stream", func(b *testing.B) {
		rc := newResty()

		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			resp, err := rc.R().SetDoNotParseResponse(true).Get(base + "/large")
			if err != nil {
				b.Fatal(err)
			}
			if resp.RawBody() == nil {
				b.Fatal("nil body")
			}
			_, _ = io.Copy(io.Discard, resp.RawBody())
			_ = resp.RawBody().Close()
		}
	})

	b.Run("fiber/stream", func(b *testing.B) {
		fc := newFiberClient()
		defer fc.Close()

		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			res, err := fc.R().SetOutput(io.Discard).Get(base + "/large")
			if err != nil {
				b.Fatal(err)
			}
			if res.StatusCode != http.StatusOK {
				b.Fatalf("status %d", res.StatusCode)
			}
		}
	})
}

func BenchmarkClients_ContextCancel(b *testing.B) {
	srv, base := benchServerSlow(b, 200*time.Millisecond)
	defer srv.Close()

	b.Run("resty/cancel", func(b *testing.B) {
		rc := newResty()
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
			_, _ = rc.R().SetContext(ctx).Get(base + "/slow")
			cancel()
		}
	})

	b.Run("fiber/cancel", func(b *testing.B) {
		fc := newFiberClient()
		defer fc.Close()
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
			_, _ = fc.R().WithContext(ctx).Get(base + "/slow")
			cancel()
		}
	})
}

func BenchmarkClients_Retry5xx(b *testing.B) {
	srv, base := benchServerRetry(b, 2)
	defer srv.Close()

	b.Run("fiber/retry", func(b *testing.B) {
		fc := newFiberClient()
		defer fc.Close()
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_, err := fc.R().
				SetRetryCount(2).
				SetRetryWaitTime(1*time.Millisecond, 2*time.Millisecond).
				Get(base + "/retry")
			if err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("resty/no-retry", func(b *testing.B) {
		rc := newResty()
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_, _ = rc.R().Get(base + "/retry")
		}
	})
}

func BenchmarkClient_JSONReaderRetry_FiberOnly(b *testing.B) {
	srv, base, _ := benchServerEcho(b, true)
	defer srv.Close()

	fc := newFiberClient()
	defer fc.Close()

	proto := bytes.NewBufferString(`{"hello":"world"}`)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		reader := bytes.NewBuffer(proto.Bytes())
		_, err := fc.R().
			SetHeader("Content-Type", "application/json").
			SetBody(reader).
			SetRetryCount(1).
			SetRetryWaitTime(1*time.Millisecond, 2*time.Millisecond).
			Post(base + "/echo")
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPools_Small(b *testing.B) {
	srv, base := benchServerSmallLarge(b)
	defer srv.Close()

	b.Run("pool=1/small", func(b *testing.B) { benchPoolGET(b, base, "/small", 1) })
	b.Run("pool=8/small", func(b *testing.B) { benchPoolGET(b, base, "/small", 8) })
	b.Run("pool=32/small", func(b *testing.B) { benchPoolGET(b, base, "/small", 32) })
}

func BenchmarkPools_Large(b *testing.B) {
	srv, base := benchServerSmallLarge(b)
	defer srv.Close()

	b.SetBytes(2 * 1024 * 1024)
	b.Run("pool=1/large", func(b *testing.B) { benchPoolGET(b, base, "/large", 1) })
	b.Run("pool=8/large", func(b *testing.B) { benchPoolGET(b, base, "/large", 8) })
	b.Run("pool=32/large", func(b *testing.B) { benchPoolGET(b, base, "/large", 32) })
}

func BenchmarkPools_ParallelSmall(b *testing.B) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	for _, size := range []int{1, 8, 32} {
		b.Run(
			func() string { return "pool=" + itoa(size) + "/parallel" }(),
			func(b *testing.B) {
				p := newFiberPool(size)
				defer p.Close()
				b.ReportAllocs()
				b.RunParallel(func(pb *testing.PB) {
					for pb.Next() {
						_, err := p.R().Get(srv.URL + "/")
						if err != nil {
							b.Fatal(err)
						}
					}
				})
			},
		)
	}
}

func BenchmarkPools_Retry5xx(b *testing.B) {
	srv, base := benchServerRetry(b, 2)
	defer srv.Close()

	for _, size := range []int{1, 8, 32} {
		b.Run(
			func() string { return "pool=" + itoa(size) + "/retry" }(),
			func(b *testing.B) {
				p := newFiberPool(size)
				defer p.Close()

				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					_, err := p.R().
						SetRetryCount(2).
						SetRetryWaitTime(1*time.Millisecond, 2*time.Millisecond).
						Get(base + "/retry")
					if err != nil {
						b.Fatal(err)
					}
				}
			},
		)
	}
}

func itoa(x int) string {
	if x == 0 {
		return "0"
	}
	neg := x < 0
	if neg {
		x = -x
	}
	buf := [20]byte{}
	i := len(buf)
	for x > 0 {
		i--
		buf[i] = byte('0' + x%10)
		x /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
