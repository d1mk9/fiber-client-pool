package client

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type Request struct {
	ctx       context.Context
	client    *Client
	method    string
	url       string
	body      any
	headers   map[string]string
	q         url.Values
	trace     bool
	traceInfo TraceInfo

	maxRespBytes int
	out          io.Writer
	retryCount   int
	retryWaitMin time.Duration
	retryWaitMax time.Duration

	mu sync.RWMutex
}

func (r *Request) EnableTrace() *Request {
	r.mu.Lock()
	r.trace = true
	r.mu.Unlock()
	return r
}

func (r *Request) WithContext(ctx context.Context) *Request {
	if ctx == nil {
		ctx = context.Background()
	}
	r.mu.Lock()
	r.ctx = ctx
	r.mu.Unlock()
	return r
}

func (r *Request) SetRetryCount(count int) *Request {
	r.mu.Lock()
	if count < 0 {
		count = 0
	}
	r.retryCount = count
	r.mu.Unlock()
	return r
}

func (r *Request) SetRetryWaitTime(min, max time.Duration) *Request {
	if min <= 0 {
		min = 100 * time.Millisecond
	}
	if max < min {
		max = min
	}
	r.mu.Lock()
	r.retryWaitMin = min
	r.retryWaitMax = max
	r.mu.Unlock()
	return r
}

func (r *Request) SetMaxResponseBytes(n int) *Request {
	r.mu.Lock()
	r.maxRespBytes = n
	r.mu.Unlock()
	return r
}

func (r *Request) SetOutput(w io.Writer) *Request {
	r.mu.Lock()
	r.out = w
	r.mu.Unlock()
	return r
}

func (r *Request) SetBody(v any) *Request {
	r.mu.Lock()
	if b, ok := v.([]byte); ok {
		r.body = append([]byte(nil), b...)
	} else {
		r.body = v
	}
	r.mu.Unlock()
	return r
}

func (r *Request) SetBodyRaw(b []byte, contentType string) *Request {
	r.mu.Lock()
	r.body = append([]byte(nil), b...)
	if r.headers == nil {
		r.headers = make(map[string]string, 4)
	}
	r.headers["Content-Type"] = contentType
	r.mu.Unlock()
	return r
}

func (r *Request) SetJSON(v any) *Request {
	r.mu.Lock()
	switch b := v.(type) {
	case []byte:
		r.body = append([]byte(nil), b...)
	case string:
		r.body = b
	default:
		r.body = v
	}
	if r.headers == nil {
		r.headers = make(map[string]string, 4)
	}
	r.headers["Content-Type"] = "application/json"
	r.mu.Unlock()
	return r
}

func (r *Request) SetHeader(k, v string) *Request {
	r.mu.Lock()
	if r.headers == nil {
		r.headers = make(map[string]string, 4)
	}
	r.headers[k] = v
	r.mu.Unlock()
	return r
}

func (r *Request) SetQueryParam(k, v string) *Request {
	r.mu.Lock()
	if r.q == nil {
		r.q = url.Values{}
	}
	r.q.Set(k, v)
	r.mu.Unlock()
	return r
}

func (r *Request) SetQueryParams(m map[string]string) *Request {
	r.mu.Lock()
	if r.q == nil {
		r.q = url.Values{}
	}
	for k, v := range m {
		r.q.Set(k, v)
	}
	r.mu.Unlock()
	return r
}

func (r *Request) Get(u string) (*Response, error) {
	r.mu.Lock()
	r.method, r.url = http.MethodGet, u
	r.mu.Unlock()
	return r.execute()
}

func (r *Request) Post(u string) (*Response, error) {
	r.mu.Lock()
	r.method, r.url = http.MethodPost, u
	r.mu.Unlock()
	return r.execute()
}

func (r *Request) Head(u string) (*Response, error) {
	r.mu.Lock()
	r.method, r.url = http.MethodHead, u
	r.mu.Unlock()
	return r.execute()
}

func (r *Request) Put(u string) (*Response, error) {
	r.mu.Lock()
	r.method, r.url = http.MethodPut, u
	r.mu.Unlock()
	return r.execute()
}

func (r *Request) Patch(u string) (*Response, error) {
	r.mu.Lock()
	r.method, r.url = http.MethodPatch, u
	r.mu.Unlock()
	return r.execute()
}

func (r *Request) Delete(u string) (*Response, error) {
	r.mu.Lock()
	r.method, r.url = http.MethodDelete, u
	r.mu.Unlock()
	return r.execute()
}

func (r *Request) Options(u string) (*Response, error) {
	r.mu.Lock()
	r.method, r.url = http.MethodOptions, u
	r.mu.Unlock()
	return r.execute()
}

func (r *Request) TraceInfo() TraceInfo {
	r.mu.RLock()
	ti := r.traceInfo
	r.mu.RUnlock()
	return ti
}

func (r *Request) execute() (*Response, error) {
	r.mu.RLock()
	method, rawURL, bodyAny := r.method, r.url, r.body
	traceOn := r.trace

	hdrs := make(map[string]string, len(r.headers))
	for k, v := range r.headers {
		hdrs[k] = v
	}
	q := make(url.Values, len(r.q))
	for k, vs := range r.q {
		q[k] = append([]string(nil), vs...)
	}

	limit := r.maxRespBytes
	if limit == 0 {
		limit = r.client.cfg.MaxResponseSize
	}
	if limit < 0 {
		limit = 0
	}
	rc := r.retryCount
	waitMin, waitMax := r.retryWaitMin, r.retryWaitMax
	if waitMax < waitMin {
		waitMax = waitMin
	}
	timeoutSec := r.client.cfg.TimeoutSeconds

	out := r.out
	ctx := r.ctx
	r.mu.RUnlock()

	if ctx == nil {
		ctx = context.Background()
	}

	if traceOn {
		r.mu.Lock()
		if r.traceInfo.Start.IsZero() {
			r.traceInfo.Start = time.Now()
		}
		r.mu.Unlock()
	}

	if dl, ok := ctx.Deadline(); ok {
		remain := time.Until(dl)
		if remain <= 0 {
			return nil, context.DeadlineExceeded
		}
		if remain < time.Duration(timeoutSec)*time.Second {
			sec := int(remain / time.Second)
			if sec <= 0 {
				sec = 1
			}
			timeoutSec = sec
		}
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	qq := u.Query()
	for k, vs := range q {
		qq[k] = append([]string(nil), vs...)
	}
	u.RawQuery = qq.Encode()
	fullURL := u.String()

	ct := strings.ToLower(hdrs["Content-Type"])
	isJSON := strings.Contains(ct, "json")
	if rd, ok := bodyAny.(io.Reader); ok && isJSON {
		if bs, er := io.ReadAll(rd); er == nil {
			bodyAny = bs
		}
	}
	if _, ok := bodyAny.(io.Reader); ok && !isJSON {
		rc = 0
	}
	attempts := rc + 1

	cfg := newHTTPCall(ctx, method, fullURL, hdrs, bodyAny, out, limit, timeoutSec, traceOn)

	tryFiber := func() bool {
		if cfg.out != nil {
			return false
		}
		_, isReader := r.body.(io.Reader)
		ct := strings.ToLower(cfg.headers["Content-Type"])
		isJSON := strings.Contains(ct, "json")
		if isReader && !isJSON {
			return false
		}
		if dl, ok := cfg.ctx.Deadline(); ok {
			if time.Until(dl) < time.Duration(cfg.timeoutSec)*time.Second {
				return false
			}
		}
		return true
	}

	var lastErr error
	attempts = rc + 1
	for attempt := 0; attempt < attempts; attempt++ {
		var (
			resp      *Response
			retryable bool
			err       error
		)

		if tryFiber() {
			resp, retryable, err = r.fiberBufferOnce(cfg)
		} else {
			resp, retryable, err = r.doHTTP(cfg)
		}

		if err == nil && resp != nil {
			return resp, nil
		}

		lastErr = err
		if attempt == attempts-1 || !retryable {
			if traceOn {
				r.mu.Lock()
				r.traceInfo.End, r.traceInfo.Err = time.Now(), lastErr
				r.mu.Unlock()
			}
			return nil, lastErr
		}
		if err := waitBackoff(ctx, waitMin, waitMax, attempt); err != nil {
			if traceOn {
				r.mu.Lock()
				r.traceInfo.End, r.traceInfo.Err = time.Now(), err
				r.mu.Unlock()
			}
			return nil, err
		}
	}
	return nil, fmt.Errorf("unreachable")
}
