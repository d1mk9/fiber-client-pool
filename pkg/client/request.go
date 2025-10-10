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

	frozen bool
	mu     sync.RWMutex
}

func (r *Request) Freeze() *Request {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.frozen {
		return r
	}

	if r.headers != nil {
		h2 := make(map[string]string, len(r.headers))
		for k, v := range r.headers {
			h2[k] = v
		}
		r.headers = h2
	}
	if r.q != nil {
		q2 := make(url.Values, len(r.q))
		for k, vs := range r.q {
			q2[k] = append([]string(nil), vs...)
		}
		r.q = q2
	}

	if rd, ok := r.body.(io.Reader); ok {
		ct := strings.ToLower(r.headers["Content-Type"])
		if strings.Contains(ct, "json") {
			if bs, er := io.ReadAll(rd); er == nil {
				r.body = append([]byte(nil), bs...)
			}
		}
	}

	r.frozen = true
	return r
}

func (r *Request) isFrozen() bool {
	r.mu.RLock()
	f := r.frozen
	r.mu.RUnlock()
	return f
}

func (r *Request) Clone() *Request {
	r.mu.RLock()
	defer r.mu.RUnlock()

	nr := &Request{
		ctx:          r.ctx,
		client:       r.client,
		method:       r.method,
		url:          r.url,
		trace:        r.trace,
		traceInfo:    r.traceInfo,
		maxRespBytes: r.maxRespBytes,
		out:          r.out,
		retryCount:   r.retryCount,
		retryWaitMin: r.retryWaitMin,
		retryWaitMax: r.retryWaitMax,
	}

	if r.headers != nil {
		h2 := make(map[string]string, len(r.headers))
		for k, v := range r.headers {
			h2[k] = v
		}
		nr.headers = h2
	}
	if r.q != nil {
		q2 := make(url.Values, len(r.q))
		for k, vs := range r.q {
			q2[k] = append([]string(nil), vs...)
		}
		nr.q = q2
	}

	switch b := r.body.(type) {
	case []byte:
		nr.body = append([]byte(nil), b...)
	case string:
		nr.body = b
	default:
		nr.body = b
	}

	return nr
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

func (r *Request) SetHeader(k, v string) *Request {
	if r.isFrozen() {
		nr := r.Clone()
		return nr.SetHeader(k, v)
	}
	r.mu.Lock()
	if r.headers == nil {
		r.headers = make(map[string]string, 4)
	}
	r.headers[k] = v
	r.mu.Unlock()
	return r
}

func (r *Request) SetQueryParam(k, v string) *Request {
	if r.isFrozen() {
		nr := r.Clone()
		return nr.SetQueryParam(k, v)
	}
	r.mu.Lock()
	if r.q == nil {
		r.q = url.Values{}
	}
	r.q.Set(k, v)
	r.mu.Unlock()
	return r
}

func (r *Request) SetJSON(v any) *Request {
	if r.isFrozen() {
		nr := r.Clone()
		return nr.SetJSON(v)
	}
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
	var (
		method, rawURL string
		bodyAny        any
		traceOn        bool

		hdrs map[string]string
		q    url.Values

		limit            int
		rc               int
		waitMin, waitMax time.Duration
		timeoutSec       int
		out              io.Writer
		ctx              context.Context
	)

	if r.isFrozen() {
		method, rawURL, bodyAny = r.method, r.url, r.body
		traceOn = r.trace

		hdrs, q = r.headers, r.q

		limit = r.maxRespBytes
		if limit == 0 {
			limit = r.client.cfg.MaxResponseSize
		}
		if limit < 0 {
			limit = 0
		}
		rc = r.retryCount
		waitMin, waitMax = r.retryWaitMin, r.retryWaitMax
		if waitMax < waitMin {
			waitMax = waitMin
		}
		timeoutSec = r.client.cfg.TimeoutSeconds

		out, ctx = r.out, r.ctx
		if ctx == nil {
			ctx = context.Background()
		}

		if traceOn && r.traceInfo.Start.IsZero() {
			r.mu.Lock()
			if r.traceInfo.Start.IsZero() {
				r.traceInfo.Start = time.Now()
			}
			r.mu.Unlock()
		}
	} else {
		r.mu.RLock()
		method, rawURL, bodyAny = r.method, r.url, r.body
		traceOn = r.trace

		hdrs = make(map[string]string, len(r.headers))
		for k, v := range r.headers {
			hdrs[k] = v
		}
		q = make(url.Values, len(r.q))
		for k, vs := range r.q {
			q[k] = append([]string(nil), vs...)
		}

		limit = r.maxRespBytes
		if limit == 0 {
			limit = r.client.cfg.MaxResponseSize
		}
		if limit < 0 {
			limit = 0
		}
		rc = r.retryCount
		waitMin, waitMax = r.retryWaitMin, r.retryWaitMax
		if waitMax < waitMin {
			waitMax = waitMin
		}
		timeoutSec = r.client.cfg.TimeoutSeconds

		out, ctx = r.out, r.ctx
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
	}

	adjustTimeout := func() error {
		if dl, ok := ctx.Deadline(); ok {
			remain := time.Until(dl)
			if remain <= 0 {
				return context.DeadlineExceeded
			}
			if remain < time.Duration(timeoutSec)*time.Second {
				sec := int(remain / time.Second)
				if sec <= 0 {
					sec = 1
				}
				timeoutSec = sec
			}
		}
		return nil
	}
	if err := adjustTimeout(); err != nil {
		return nil, err
	}

	buildURL := func() (string, error) {
		u, err := url.Parse(rawURL)
		if err != nil {
			return "", err
		}
		qq := u.Query()
		for k, vs := range q {
			qq[k] = append([]string(nil), vs...)
		}
		u.RawQuery = qq.Encode()
		return u.String(), nil
	}
	fullURL, err := buildURL()
	if err != nil {
		return nil, err
	}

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

	{
		_, isReader := bodyAny.(io.Reader)
		useFiber := (out == nil) &&
			!(isReader && !isJSON)

		if useFiber {
			if dl, ok := ctx.Deadline(); ok && time.Until(dl) < time.Duration(timeoutSec)*time.Second {
				useFiber = false
			}
		}

		cfg := newHTTPCall(ctx, method, fullURL, hdrs, bodyAny, out, limit, timeoutSec, traceOn)

		var lastErr error
		for attempt := 0; attempt < attempts; attempt++ {
			var (
				resp      *Response
				retryable bool
				er        error
			)

			if useFiber {
				resp, retryable, er = r.fiberBufferOnce(cfg)
			} else {
				resp, retryable, er = r.doHTTP(cfg)
			}

			if er == nil && resp != nil {
				return resp, nil
			}

			lastErr = er
			if attempt == attempts-1 || !retryable {
				if traceOn {
					r.mu.Lock()
					r.traceInfo.End, r.traceInfo.Err = time.Now(), lastErr
					r.mu.Unlock()
				}
				return nil, lastErr
			}

			if er := waitBackoff(ctx, waitMin, waitMax, attempt); er != nil {
				if traceOn {
					r.mu.Lock()
					r.traceInfo.End, r.traceInfo.Err = time.Now(), er
					r.mu.Unlock()
				}
				return nil, er
			}
		}
	}

	return nil, fmt.Errorf("unreachable")
}
