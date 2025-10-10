package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"fiberclientpool/pkg/config"
)

func startEchoServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()

	mux := http.NewServeMux()

	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Body-Len", fmt.Sprintf("%d", len(body)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	})

	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	srv := httptest.NewServer(mux)
	return srv, srv.URL
}

func startTestServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()

	mux := http.NewServeMux()

	mux.HandleFunc("/get", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("/echo-json", func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Echo-Len", fmt.Sprintf("%d", len(body)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	})

	mux.HandleFunc("/status418", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot) // 418
		_, _ = w.Write([]byte("teapot"))
	})

	mux.HandleFunc("/cookies", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", "a=1; Path=/")
		w.Header().Add("Set-Cookie", "b=2; Path=/")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) {
		b := bytes.Repeat([]byte("x"), 128*1024)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(b)
	})

	mux.HandleFunc("/head", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("X-Head", "1")
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/options", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodOptions {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Allow", "GET,POST,PUT,PATCH,DELETE,HEAD,OPTIONS")
		w.WriteHeader(http.StatusNoContent)
	})

	srv := httptest.NewServer(mux)
	return srv, srv.URL
}

func startRaceTestServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	mux := http.NewServeMux()

	mux.HandleFunc("/get", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Echo-Len", fmt.Sprintf("%d", len(b)))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(b)
	})

	srv := httptest.NewServer(mux)
	return srv, srv.URL
}

func newClient(t *testing.T) *Client {
	t.Helper()
	return New(config.DefaultConfig())
}

func newTestClient(t *testing.T) *Client {
	t.Helper()
	cfg := config.DefaultConfig()
	return New(cfg)
}

func newRaceClient(t *testing.T) *Client {
	t.Helper()
	cfg := config.DefaultConfig()
	return New(cfg)
}

func TestGET_SimpleOK(t *testing.T) {
	srv, base := startTestServer(t)
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	res, err := c.R().Get(base + "/get")
	if err != nil {
		t.Fatalf("GET error: %v", err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", res.StatusCode)
	}
	if ct := res.Header("Content-Type"); ct != "application/json" {
		t.Fatalf("want Content-Type application/json, got %q", ct)
	}
	if string(res.Body) != `{"ok":true}` {
		t.Fatalf("unexpected body: %q", string(res.Body))
	}
}

func TestPOST_Echo_BodyAndHeader(t *testing.T) {
	srv, base := startTestServer(t)
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	reqObj := map[string]string{"hello": "world"}

	res, err := c.R().
		SetJSON(reqObj).
		Post(base + "/echo-json")
	if err != nil {
		t.Fatalf("POST error: %v", err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", res.StatusCode)
	}

	gotBody := res.Body
	gotLen := res.Header("X-Echo-Len")
	if gotLen != fmt.Sprintf("%d", len(gotBody)) {
		t.Fatalf("length header mismatch: want %d, got %s", len(gotBody), gotLen)
	}

	var got map[string]string
	if err := json.Unmarshal(gotBody, &got); err != nil {
		t.Fatalf("response isn't valid JSON: %v, body=%q", err, string(gotBody))
	}
	if !reflect.DeepEqual(got, reqObj) {
		t.Fatalf("json mismatch: want %#v, got %#v", reqObj, got)
	}
}

func TestTrace_EnableTrace_PopulatesTimes(t *testing.T) {
	srv, base := startTestServer(t)
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	res, err := c.R().EnableTrace().Get(base + "/get")
	if err != nil {
		t.Fatalf("GET error: %v", err)
	}
	ti := res.Request.TraceInfo()
	if ti.Start.IsZero() || ti.FirstByte.IsZero() || ti.End.IsZero() {
		t.Fatalf("trace times should be non-zero: %+v", ti)
	}
	if ti.End.Before(ti.Start) {
		t.Fatalf("trace end before start: %+v", ti)
	}
}

func TestNon2xx_IsNotTransportError(t *testing.T) {
	srv, base := startTestServer(t)
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	res, err := c.R().Get(base + "/status418")
	if err != nil {
		t.Fatalf("unexpected transport error: %v", err)
	}
	if res.StatusCode != http.StatusTeapot {
		t.Fatalf("want 418, got %d", res.StatusCode)
	}
	if !strings.Contains(string(res.Body), "teapot") {
		t.Fatalf("unexpected body: %q", string(res.Body))
	}
}

func TestHeaders_SetCookie_Exists(t *testing.T) {
	srv, base := startTestServer(t)
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	res, err := c.R().Get(base + "/cookies")
	if err != nil {
		t.Fatalf("GET error: %v", err)
	}
	if sc := res.Header("Set-Cookie"); sc == "" {
		t.Fatalf("expected at least one Set-Cookie header")
	}
}

func TestChain_LikeResty(t *testing.T) {
	srv, base := startTestServer(t)
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	res, err := c.R().EnableTrace().Get(base + "/get")
	if err != nil {
		t.Fatalf("GET error: %v", err)
	}
	_ = res.Request.TraceInfo()
}

func TestClose_NoPanic(t *testing.T) {
	c := newTestClient(t)
	if err := c.Close(); err != nil {
		t.Fatalf("Close returned error: %v", err)
	}
}

func TestParallel_OneClientManyRequests(t *testing.T) {
	srv, base := startEchoServer(t)
	defer srv.Close()

	c := newClient(t)
	defer c.Close()

	const N = 100
	var wg sync.WaitGroup
	wg.Add(N)

	errs := make(chan error, N)

	for i := 0; i < N; i++ {
		go func(i int) {
			defer wg.Done()
			res, err := c.R().
				SetHeader("X-I", fmt.Sprintf("%d", i)).
				Get(base + "/ok")
			if err != nil {
				errs <- fmt.Errorf("goroutine %d: %w", i, err)
				return
			}
			if res.StatusCode != http.StatusOK {
				errs <- fmt.Errorf("goroutine %d: status=%d", i, res.StatusCode)
				return
			}
		}(i)
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		t.Fatalf("parallel request failed: %v", err)
	}
}

func TestFreeze_SetBodyRaw_ByteMutation(t *testing.T) {
	srv, base := startEchoServer(t)
	defer srv.Close()

	c := newClient(t)
	defer c.Close()

	orig := []byte(`{"hello":"world"}`)
	mut := make([]byte, len(orig))
	copy(mut, orig)

	req := c.R().SetBodyRaw(mut, "application/json")

	for i := range mut {
		mut[i] = 'x'
	}

	res, err := req.Post(base + "/echo")
	if err != nil {
		t.Fatalf("POST error: %v", err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", res.StatusCode)
	}

	var got map[string]string
	if err := json.Unmarshal(res.Body, &got); err != nil {
		t.Fatalf("invalid JSON echoed: %v. body=%q", err, string(res.Body))
	}
	want := map[string]string{"hello": "world"}
	if got["hello"] != want["hello"] {
		t.Fatalf("json mismatch: got=%v want=%v", got, want)
	}
}

func TestSetJSON_ByteAndString_Raw(t *testing.T) {
	srv, base := startEchoServer(t)
	defer srv.Close()

	c := newClient(t)
	defer c.Close()

	type payload struct {
		Hello string `json:"hello"`
	}

	{
		raw := []byte(`{"hello":"byte"}`)
		res, err := c.R().SetJSON(raw).Post(base + "/echo")
		if err != nil {
			t.Fatalf("POST error (byte): %v", err)
		}
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status (byte): %d", res.StatusCode)
		}
		var got payload
		if err := json.Unmarshal(res.Body, &got); err != nil {
			t.Fatalf("invalid JSON (byte): %v, body=%q", err, string(res.Body))
		}
		if got.Hello != "byte" {
			t.Fatalf("mismatch (byte): got=%q", got.Hello)
		}
	}

	{
		raw := `{"hello":"string"}`
		res, err := c.R().SetJSON(raw).Post(base + "/echo")
		if err != nil {
			t.Fatalf("POST error (string): %v", err)
		}
		if res.StatusCode != http.StatusOK {
			t.Fatalf("status (string): %d", res.StatusCode)
		}
		var got payload
		if err := json.Unmarshal(res.Body, &got); err != nil {
			t.Fatalf("invalid JSON (string): %v, body=%q", err, string(res.Body))
		}
		if got.Hello != "string" {
			t.Fatalf("mismatch (string): got=%q", got.Hello)
		}
	}
}

func TestRequest_NoRace_OnConcurrentSettersAndExecute(t *testing.T) {
	srv, base := startRaceTestServer(t)
	defer srv.Close()

	c := newRaceClient(t)
	defer c.Close()

	const goroutines = 32
	const iters = 32

	var wg sync.WaitGroup
	wg.Add(goroutines)

	for g := 0; g < goroutines; g++ {
		go func(id int) {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				r := c.R().EnableTrace().
					SetHeader("X-Worker", fmt.Sprintf("g-%d", id)).
					SetQueryParam("i", fmt.Sprintf("%d", i))

				done := make(chan struct{})
				go func() {
					for j := 0; j < 5; j++ {
						r.SetHeader("X-J", fmt.Sprintf("%d", j))
						r.SetQueryParam("q", fmt.Sprintf("v-%d", j))
						time.Sleep(50 * time.Microsecond)
					}
					close(done)
				}()

				res, err := r.Get(base + "/get")
				if err != nil {
					t.Fatalf("GET error: %v", err)
				}
				if res.StatusCode != http.StatusOK {
					t.Fatalf("want 200, got %d", res.StatusCode)
				}
				if ct := res.Header("Content-Type"); ct != "application/json" {
					t.Fatalf("Content-Type mismatch: %q", ct)
				}
				if !strings.Contains(string(res.Body), "ok") {
					t.Fatalf("unexpected body: %q", string(res.Body))
				}

				ti := res.Request.TraceInfo()
				if ti.Start.IsZero() || ti.FirstByte.IsZero() || ti.End.IsZero() {
					t.Fatalf("trace is empty: %+v", ti)
				}
				<-done
			}
		}(g)
	}

	wg.Wait()
}

func TestRequest_BodyBytes_SnapshotWhenMutated(t *testing.T) {
	srv, base := startRaceTestServer(t)
	defer srv.Close()

	c := newRaceClient(t)
	defer c.Close()

	orig := []byte(`{"hello":"world"}`)

	r := c.R().SetHeader("Content-Type", "application/json").SetBody(orig)

	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		for i := 0; i < 64; i++ {
			if len(orig) > 2 {
				orig[1] = byte('a' + (i % 26))
			}
			time.Sleep(50 * time.Microsecond)
		}
	}()

	results := make(chan []byte, 64)
	go func() {
		defer wg.Done()
		for i := 0; i < 64; i++ {
			res, err := r.Post(base + "/echo")
			if err != nil {
				t.Errorf("POST error: %v", err)
				return
			}
			results <- append([]byte(nil), res.Body...)
			time.Sleep(50 * time.Microsecond)
		}
	}()

	wg.Wait()
	close(results)

	want := map[string]string{"hello": "world"}
	for body := range results {
		var got map[string]string
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatalf("response isn't valid JSON: %v, body=%q", err, string(body))
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("JSON changed due to mutation (need copy in execute for []byte): got=%v want=%v", got, want)
		}
	}
}

func TestRequest_POST_JSON_NoRace(t *testing.T) {
	srv, base := startRaceTestServer(t)
	defer srv.Close()

	c := newRaceClient(t)
	defer c.Close()

	payload := map[string]string{"hello": "world"}

	res, err := c.R().SetJSON(payload).Post(base + "/echo")
	if err != nil {
		t.Fatalf("POST error: %v", err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", res.StatusCode)
	}

	var got map[string]string
	if err := json.Unmarshal(res.Body, &got); err != nil {
		t.Fatalf("response isn't JSON: %v, body=%q", err, string(res.Body))
	}
	if !reflect.DeepEqual(got, payload) {
		t.Fatalf("json mismatch: got=%v want=%v", got, payload)
	}
}

func TestHTTPMethods_All(t *testing.T) {
	srv, base := startTestServer(t)
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	if res, err := c.R().SetJSON(map[string]int{"x": 1}).Put(base + "/echo-json"); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("PUT failed: res=%v err=%v", res, err)
	}
	if res, err := c.R().SetJSON(map[string]int{"x": 2}).Patch(base + "/echo-json"); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("PATCH failed: res=%v err=%v", res, err)
	}
	if res, err := c.R().Delete(base + "/get"); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("DELETE failed: res=%v err=%v", res, err)
	}
	if res, err := c.R().Head(base + "/head"); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("HEAD failed: res=%v err=%v", res, err)
	} else if len(res.Body) != 0 {
		t.Fatalf("HEAD should have empty body, got %d bytes", len(res.Body))
	}
	if res, err := c.R().Options(base + "/options"); err != nil || (res.StatusCode != http.StatusNoContent && res.StatusCode != http.StatusOK) {
		t.Fatalf("OPTIONS failed: res=%v err=%v", res, err)
	}
}

func TestMaxResponseBytes_RequestLevel_LimitExceeded(t *testing.T) {
	srv, base := startTestServer(t)
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	_, err := c.R().SetMaxResponseBytes(16 * 1024).Get(base + "/big")
	if err == nil {
		t.Fatalf("expected error for too large response, got nil")
	}
	if !strings.Contains(err.Error(), "response too large") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMaxResponseBytes_ClientDefault_LimitExceeded(t *testing.T) {
	srv, base := startTestServer(t)
	defer srv.Close()

	cfg := config.DefaultConfig()
	cfg.MaxResponseSize = 32 * 1024
	c := New(cfg)
	defer c.Close()

	_, err := c.R().Get(base + "/big")
	if err == nil {
		t.Fatalf("expected error for too large response by client default, got nil")
	}
	if !strings.Contains(err.Error(), "response too large") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSetOutput_WritesAndBodyNil(t *testing.T) {
	srv, base := startTestServer(t)
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	var buf bytes.Buffer
	res, err := c.R().SetOutput(&buf).Get(base + "/big")
	if err != nil {
		t.Fatalf("GET error: %v", err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", res.StatusCode)
	}
	if res.Body != nil {
		t.Fatalf("expected Body == nil when SetOutput is used")
	}
	if buf.Len() != 128*1024 {
		t.Fatalf("writer length mismatch: got %d want %d", buf.Len(), 128*1024)
	}
}

func TestRetry_5xxThenSuccess(t *testing.T) {
	var attempts int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n <= 2 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	res, err := c.R().
		SetRetryCount(2).
		SetRetryWaitTime(10*time.Millisecond, 20*time.Millisecond).
		Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("request error: %v", err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("want 200 after retries, got %d", res.StatusCode)
	}
	if got := atomic.LoadInt32(&attempts); got != 3 {
		t.Fatalf("attempts mismatch: got %d want %d", got, 3)
	}
}

func TestRetry_429ThenSuccess(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("slow down"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	res, err := c.R().
		SetRetryCount(1).
		SetRetryWaitTime(10*time.Millisecond, 20*time.Millisecond).
		Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("request error: %v", err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("want 200 after retry, got %d", res.StatusCode)
	}
	if atomic.LoadInt32(&attempts) != 2 {
		t.Fatalf("attempts mismatch: got %d want %d", attempts, 2)
	}
}

func TestRetry_NoRetryOn4xx(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("bad"))
	}))
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	res, err := c.R().
		SetRetryCount(5).
		SetRetryWaitTime(1*time.Millisecond, 2*time.Millisecond).
		Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("request error: %v", err)
	}
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("want 400, got %d", res.StatusCode)
	}
	if atomic.LoadInt32(&attempts) != 1 {
		t.Fatalf("attempts mismatch: got %d want %d", attempts, 1)
	}
}

func TestRetry_DisabledForReader(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	reader := strings.NewReader("plain-stream")

	res, err := c.R().
		SetRetryCount(3).
		SetRetryWaitTime(1*time.Millisecond, 2*time.Millisecond).
		SetBody(reader).
		Post(srv.URL + "/")

	if err != nil {
		t.Fatalf("request error: %v", err)
	}
	if res.StatusCode != http.StatusInternalServerError {
		t.Fatalf("want 500 (no retries for Reader), got %d", res.StatusCode)
	}
	if atomic.LoadInt32(&attempts) != 1 {
		t.Fatalf("attempts mismatch: got %d want %d", attempts, 1)
	}
}

func TestContext_DeadlineExceeded_Fiber(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := c.R().WithContext(ctx).Get(srv.URL + "/slow")
	if err == nil {
		t.Fatalf("expected context deadline exceeded, got nil")
	}
	if !errors.Is(err, context.DeadlineExceeded) && ctx.Err() != context.DeadlineExceeded {
		t.Fatalf("unexpected err: %v", err)
	}
}

func TestContext_CancelDuringBackoff(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom"))
	}))
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		time.Sleep(30 * time.Millisecond)
		cancel()
	}()

	_, err := c.R().
		WithContext(ctx).
		SetRetryCount(3).
		SetRetryWaitTime(100*time.Millisecond, 100*time.Millisecond).
		Get(srv.URL + "/")
	if err == nil {
		t.Fatalf("expected context cancellation, got nil")
	}
	if !errors.Is(err, context.Canceled) && ctx.Err() != context.Canceled {
		t.Fatalf("unexpected err: %v", err)
	}
}

func TestContext_Cancel_StreamCopy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fl, _ := w.(http.Flusher)
		for i := 0; i < 100; i++ {
			_, _ = w.Write(bytes.Repeat([]byte("x"), 1024))
			if fl != nil {
				fl.Flush()
			}
			time.Sleep(5 * time.Millisecond)
		}
	}))
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	ctx, cancel := context.WithCancel(context.Background())

	var buf bytes.Buffer
	done := make(chan struct{})
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
		close(done)
	}()

	_, err := c.R().
		WithContext(ctx).
		SetOutput(&buf).
		Get(srv.URL + "/")
	<-done

	if err == nil {
		t.Fatalf("expected context cancellation during stream, got nil")
	}
}

func TestTrace_Stream_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	var buf bytes.Buffer
	res, err := c.R().EnableTrace().SetOutput(&buf).Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("stream GET error: %v", err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status: %d", res.StatusCode)
	}
	ti := res.Request.TraceInfo()
	if ti.Start.IsZero() || ti.FirstByte.IsZero() || ti.End.IsZero() {
		t.Fatalf("trace times must be set: %+v", ti)
	}
	if !(ti.Start.Before(ti.FirstByte) || ti.Start.Equal(ti.FirstByte)) || ti.End.Before(ti.FirstByte) {
		t.Fatalf("trace ordering wrong: %+v", ti)
	}
}

func TestTrace_Stream_Cancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl, _ := w.(http.Flusher)
		for i := 0; i < 100; i++ {
			_, _ = w.Write([]byte("chunk"))
			if fl != nil {
				fl.Flush()
			}
			time.Sleep(5 * time.Millisecond)
		}
	}))
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	var buf bytes.Buffer
	req := c.R().EnableTrace().SetOutput(&buf).WithContext(ctx)
	_, err := req.Get(srv.URL + "/")
	if err == nil {
		t.Fatalf("expected cancel/timeout error, got nil")
	}
	ti := req.TraceInfo()
	if ti.End.IsZero() {
		t.Fatalf("trace End must be set on cancel: %+v", ti)
	}
	if ti.Err == nil {
		t.Fatalf("trace Err must be set on cancel")
	}
}

func TestClientDefaults_RetryPolicy_AppliedToNewRequests(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n <= 2 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	c.SetRetryPolicy(2, 5*time.Millisecond, 5*time.Millisecond)

	res, err := c.R().Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("request error: %v", err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", res.StatusCode)
	}
	if got := atomic.LoadInt32(&attempts); got != 3 {
		t.Fatalf("attempts mismatch: got %d want %d", got, 3)
	}
}

func TestJSONReader_Retries(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	reader := strings.NewReader(`{"x":1}`)
	res, err := c.R().
		SetHeader("Content-Type", "application/json").
		SetBody(reader).
		SetRetryCount(1).
		SetRetryWaitTime(5*time.Millisecond, 5*time.Millisecond).
		Post(srv.URL + "/")
	if err != nil {
		t.Fatalf("request error: %v", err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("want 200 after retry, got %d", res.StatusCode)
	}
	if got := atomic.LoadInt32(&attempts); got != 2 {
		t.Fatalf("attempts mismatch: got %d want %d", got, 2)
	}
}

func TestSetOutput_Stream_LimitExceeded(t *testing.T) {
	big := bytes.Repeat([]byte("x"), 64*1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(big)
	}))
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	var buf bytes.Buffer
	_, err := c.R().
		SetOutput(&buf).
		SetMaxResponseBytes(16 * 1024).
		Get(srv.URL + "/")
	if err == nil {
		t.Fatalf("expected error for too large stream, got nil")
	}
	if !strings.Contains(err.Error(), "response too large") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSetQueryParams_MergeAndEncode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()

		type M map[string][]string
		b, _ := json.Marshal(M(q))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(b)
	}))
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	res, err := c.R().
		SetQueryParams(map[string]string{
			"a": "1",
			"b": "2",
		}).
		SetQueryParam("b", "22").
		SetQueryParam("c", "3").
		Get(srv.URL + "/")
	if err != nil {
		t.Fatalf("GET error: %v", err)
	}
	var got map[string][]string
	if err := json.Unmarshal(res.Body, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	want := map[string][]string{
		"a": {"1"},
		"b": {"22"},
		"c": {"3"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("query mismatch: got=%v want=%v", got, want)
	}
}

func TestHEAD_Stream_EmptyBody(t *testing.T) {
	srv, base := startTestServer(t)
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	var buf bytes.Buffer
	res, err := c.R().SetOutput(&buf).Head(base + "/head")
	if err != nil {
		t.Fatalf("HEAD error: %v", err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status: %d", res.StatusCode)
	}
	if buf.Len() != 0 {
		t.Fatalf("HEAD must not write body, got %d bytes", buf.Len())
	}
}

func TestFreeze_ParallelExecute_JSONBody_OK(t *testing.T) {
	srv, base := startEchoServer(t)
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	// реплейбл тело
	orig := []byte(`{"hello":"world","n":42}`)
	req := c.R().
		SetHeader("Content-Type", "application/json").
		SetBody(orig).
		Freeze() // замораживаем, чтобы доп. копий/локов не было

	const N = 64
	var wg sync.WaitGroup
	wg.Add(N)

	errs := make(chan error, N)
	results := make(chan []byte, N)

	for i := 0; i < N; i++ {
		go func() {
			defer wg.Done()
			res, err := req.Post(base + "/echo")
			if err != nil {
				errs <- err
				return
			}
			if res.StatusCode != http.StatusOK {
				errs <- fmt.Errorf("status=%d", res.StatusCode)
				return
			}
			results <- append([]byte(nil), res.Body...)
		}()
	}

	wg.Wait()
	close(errs)
	close(results)

	for err := range errs {
		t.Fatalf("parallel execute failed: %v", err)
	}

	// все ответы должны быть идентичны оригиналу
	for body := range results {
		if !bytes.Equal(body, orig) {
			t.Fatalf("mismatch: got=%q want=%q", string(body), string(orig))
		}
	}
}

func TestClone_ParallelExecute_NonReplayableReader_OK(t *testing.T) {
	srv, base := startEchoServer(t)
	defer srv.Close()

	c := newTestClient(t)
	defer c.Close()

	// базовый запрос без тела — будем клонировать и подставлять свой io.Reader на каждый запуск
	baseReq := c.R().
		SetHeader("Content-Type", "text/plain")

	const N = 64
	var wg sync.WaitGroup
	wg.Add(N)

	errs := make(chan error, N)

	for i := 0; i < N; i++ {
		i := i
		go func() {
			defer wg.Done()
			payload := fmt.Sprintf("stream-%03d", i)

			// КЛЮЧЕВОЕ: клон + свой reader на каждый параллельный вызов
			req := baseReq.Clone().SetBody(strings.NewReader(payload))

			res, err := req.Post(base + "/echo")
			if err != nil {
				errs <- fmt.Errorf("post error: %w", err)
				return
			}
			if res.StatusCode != http.StatusOK {
				errs <- fmt.Errorf("status=%d", res.StatusCode)
				return
			}
			if string(res.Body) != payload {
				errs <- fmt.Errorf("echo mismatch: got=%q want=%q", string(res.Body), payload)
				return
			}
		}()
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		t.Fatalf("parallel clone+reader failed: %v", err)
	}
}
