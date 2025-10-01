package client

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"fiberclientpool/pkg/config"
)

func startTestServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()

	mux := http.NewServeMux()

	mux.HandleFunc("/get", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/plain")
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

	srv := httptest.NewServer(mux)
	return srv, srv.URL
}

func newTestClient(t *testing.T) *Client {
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
	ct := res.Header("Content-Type")
	if ct != "application/json" {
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

	// что хотим отправить как JSON
	reqObj := map[string]string{"hello": "world"}

	res, err := c.R().
		SetJSON(reqObj). // просим JSON-сериализацию
		Post(base + "/echo")
	if err != nil {
		t.Fatalf("POST error: %v", err)
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", res.StatusCode)
	}

	// 1) Длина — по фактическому телу
	gotBody := res.Body
	gotLen := res.Header("X-Echo-Len")
	if gotLen != fmt.Sprintf("%d", len(gotBody)) {
		t.Fatalf("length header mismatch: want %d, got %s", len(gotBody), gotLen)
	}

	// 2) Семантическая проверка JSON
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

	res, err := c.R().
		EnableTrace().
		Get(base + "/get")
	if err != nil {
		t.Fatalf("GET error: %v", err)
	}

	_ = res.Request.TraceInfo() // просто вызов, что метод есть
}

func TestClose_NoPanic(t *testing.T) {
	c := newTestClient(t)
	if err := c.Close(); err != nil {
		t.Fatalf("Close returned error: %v", err)
	}
}
