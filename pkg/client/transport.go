package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	fibercli "github.com/gofiber/fiber/v3/client"
)

var (
	ErrResponseTooLarge = errors.New("response too large")
	ErrRetryableStatus  = errors.New("retryable http status")
)

type httpCall struct {
	ctx        context.Context
	method     string
	url        string
	headers    map[string]string
	body       any
	out        io.Writer
	limit      int
	timeoutSec int
	traceOn    bool
}

func newHTTPCall(
	ctx context.Context,
	method, fullURL string,
	hdrs map[string]string,
	body any,
	out io.Writer,
	limit, timeoutSec int,
	traceOn bool,
) httpCall {
	if ctx == nil {
		ctx = context.Background()
	}

	return httpCall{
		ctx:        ctx,
		method:     method,
		url:        fullURL,
		headers:    hdrs,
		body:       body,
		out:        out,
		limit:      limit,
		timeoutSec: timeoutSec,
		traceOn:    traceOn,
	}
}

func (r *Request) fiberBufferOnce(c httpCall) (*Response, bool, error) {
	cli := r.client.cli

	cfg := fibercli.Config{
		Timeout: time.Duration(c.timeoutSec) * time.Second,
		Header:  c.headers,
	}

	var body any
	ct := strings.ToLower(c.headers["Content-Type"])
	isJSON := strings.Contains(ct, "json")

	switch b := c.body.(type) {
	case []byte:
		if isJSON {
			body = json.RawMessage(b)
		} else {
			body = b
		}
	case string:
		if isJSON {
			body = json.RawMessage([]byte(b))
		} else {
			body = b
		}
	case url.Values:
		if c.headers["Content-Type"] == "" {
			c.headers["Content-Type"] = "application/x-www-form-urlencoded"
		}
		body = b.Encode()
	case io.Reader:
		body = b
	default:
		if b != nil {
			if c.headers["Content-Type"] == "" {
				c.headers["Content-Type"] = "application/json"
			}
			body = b
		}
	}

	if c.method != http.MethodGet && c.method != http.MethodHead && body != nil {
		cfg.Body = body
	}

	var (
		fr  *fibercli.Response
		err error
	)
	switch c.method {
	case http.MethodGet:
		fr, err = cli.Get(c.url, cfg)
	case http.MethodPost:
		fr, err = cli.Post(c.url, cfg)
	case http.MethodHead:
		fr, err = cli.Head(c.url, cfg)
	case http.MethodPut:
		fr, err = cli.Put(c.url, cfg)
	case http.MethodPatch:
		fr, err = cli.Patch(c.url, cfg)
	case http.MethodDelete:
		fr, err = cli.Delete(c.url, cfg)
	case http.MethodOptions:
		fr, err = cli.Options(c.url, cfg)
	default:
		return nil, false, fmt.Errorf("method %q not implemented", c.method)
	}
	if err != nil {
		return nil, true, err
	}

	if c.traceOn {
		now := time.Now()
		r.mu.Lock()
		if r.traceInfo.FirstByte.IsZero() {
			r.traceInfo.FirstByte = now
		}
		r.traceInfo.End, r.traceInfo.Err = now, nil
		r.mu.Unlock()
	}

	bodyBytes := fr.Body()
	if c.limit > 0 && len(bodyBytes) > c.limit {
		return nil, true, ErrResponseTooLarge
	}

	code := fr.StatusCode()
	if code == http.StatusTooManyRequests || (code >= 500 && code <= 599) {
		return nil, true, ErrRetryableStatus
	}

	hh := http.Header{}
	for k, vs := range fr.Headers() {
		for _, vv := range vs {
			hh.Add(k, vv)
		}
	}

	return &Response{
		StatusCode: code,
		Body:       bodyBytes,
		Request:    r,
		Headers:    hh,
	}, false, nil
}

func (r *Request) doHTTP(c httpCall) (*Response, bool, error) {
	ctx := c.ctx
	method := c.method
	fullURL := c.url
	hdrs := c.headers
	bodyAny := c.body
	out := c.out
	limit := c.limit
	timeoutSec := c.timeoutSec
	traceOn := c.traceOn

	var fixedBody []byte
	bodyIsReader := false

	switch b := bodyAny.(type) {
	case []byte:
		fixedBody = b
	case string:
		fixedBody = []byte(b)
	case url.Values:
		if hdrs["Content-Type"] == "" {
			hdrs["Content-Type"] = "application/x-www-form-urlencoded"
		}
		fixedBody = []byte(b.Encode())
	case io.Reader:
		bodyIsReader = true
	default:
		if b != nil {
			if hdrs["Content-Type"] == "" {
				hdrs["Content-Type"] = "application/json"
			}
			if enc, _ := json.Marshal(b); enc != nil {
				fixedBody = enc
			}
		}
	}

	var reqBody io.Reader
	if method != http.MethodGet && method != http.MethodHead {
		if bodyIsReader {
			reqBody = bodyAny.(io.Reader)
		} else if len(fixedBody) > 0 {
			reqBody = bytes.NewReader(fixedBody)
		}
	}

	if timeoutSec > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(ctx, method, fullURL, reqBody)
	if err != nil {
		return nil, false, err
	}
	for k, v := range hdrs {
		req.Header.Set(k, v)
	}

	httpc := r.client.httpc
	resp, err := httpc.Do(req)
	if err != nil {
		return nil, !bodyIsReader, err
	}
	defer resp.Body.Close()

	if traceOn {
		r.mu.Lock()
		r.traceInfo.FirstByte = time.Now()
		r.mu.Unlock()
	}

	if limit > 0 && resp.ContentLength > 0 && resp.ContentLength > int64(limit) {
		return nil, !bodyIsReader, ErrResponseTooLarge
	}

	var buf *bytes.Buffer
	dst := out
	if dst == nil {
		buf = &bytes.Buffer{}
		dst = buf
	}

	if limit <= 0 {
		if _, er := io.Copy(dst, resp.Body); er != nil {
			if traceOn {
				r.mu.Lock()
				r.traceInfo.End, r.traceInfo.Err = time.Now(), er
				r.mu.Unlock()
			}
			return nil, !bodyIsReader, er
		}
	} else {
		if _, er := io.CopyN(dst, resp.Body, int64(limit)); er != nil && er != io.EOF {
			if traceOn {
				r.mu.Lock()
				r.traceInfo.End, r.traceInfo.Err = time.Now(), er
				r.mu.Unlock()
			}
			return nil, !bodyIsReader, er
		}
		var one [1]byte
		if _, er2 := resp.Body.Read(one[:]); er2 != io.EOF {
			if traceOn {
				r.mu.Lock()
				r.traceInfo.End, r.traceInfo.Err = time.Now(), ErrResponseTooLarge
				r.mu.Unlock()
			}
			return nil, !bodyIsReader, ErrResponseTooLarge
		}
	}

	hh := http.Header{}
	for k, vs := range resp.Header {
		for _, vv := range vs {
			hh.Add(k, vv)
		}
	}
	code := resp.StatusCode

	var bodyBytes []byte
	if out == nil && buf != nil {
		bodyBytes = buf.Bytes()
	}

	respObj := &Response{
		StatusCode: code,
		Body:       bodyBytes,
		Request:    r,
		Headers:    hh,
	}

	if bodyIsReader {
		if traceOn {
			r.mu.Lock()
			r.traceInfo.End, r.traceInfo.Err = time.Now(), nil
			r.mu.Unlock()
		}
		return respObj, false, nil
	}

	if code == http.StatusTooManyRequests || (code >= 500 && code <= 599) {
		return nil, true, ErrRetryableStatus
	}

	if traceOn {
		r.mu.Lock()
		r.traceInfo.End, r.traceInfo.Err = time.Now(), nil
		r.mu.Unlock()
	}
	return respObj, false, nil
}
