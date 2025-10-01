package client

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	fibercli "github.com/gofiber/fiber/v3/client"
)

type Request struct {
	client    *Client
	method    string
	url       string
	body      any
	headers   map[string]string
	q         url.Values
	trace     bool
	traceInfo TraceInfo
}

func (r *Request) EnableTrace() *Request {
	r.trace = true
	return r
}

func (r *Request) SetBody(v any) *Request {
	r.body = v
	return r
}
func (r *Request) SetBodyRaw(b []byte, contentType string) *Request {
	r.body = b
	r.SetHeader("Content-Type", contentType)
	return r
}

func (r *Request) SetJSON(v any) *Request {
	r.body = v
	if r.headers == nil || r.headers["Content-Type"] == "" {
		r.SetHeader("Content-Type", "application/json")
	}
	return r
}
func (r *Request) SetHeader(k, v string) *Request {
	if r.headers == nil {
		r.headers = make(map[string]string, 4)
	}
	r.headers[k] = v
	return r
}

func (r *Request) SetQueryParam(k, v string) *Request {
	if r.q == nil {
		r.q = url.Values{}
	}
	r.q.Set(k, v)
	return r
}

func (r *Request) SetQueryParams(m map[string]string) *Request {
	if r.q == nil {
		r.q = url.Values{}
	}
	for k, v := range m {
		r.q.Set(k, v)
	}
	return r
}

func (r *Request) Get(u string) (*Response, error) {
	r.method, r.url = http.MethodGet, u
	return r.execute()
}

func (r *Request) Post(u string) (*Response, error) {
	r.method, r.url = http.MethodPost, u
	return r.execute()
}

func (r *Request) TraceInfo() TraceInfo {
	return r.traceInfo
}

func (r *Request) execute() (*Response, error) {
	if r.trace {
		r.traceInfo.Start = time.Now()
	}

	u, err := url.Parse(r.url)
	if err != nil {
		return nil, err
	}

	if len(r.q) > 0 {
		q := u.Query()
		for k, vals := range r.q {
			for _, v := range vals {
				q.Add(k, v)
			}
		}
		u.RawQuery = q.Encode()
	}

	fullURL := u.String()

	var body any
	switch b := r.body.(type) {
	case []byte, string, io.Reader:
		body = b

	case url.Values:
		if r.headers == nil || r.headers["Content-Type"] == "" {
			r.SetHeader("Content-Type", "application/x-www-form-urlencoded")
		}
		body = b.Encode()

	default:
		if b != nil {
			if r.headers == nil || r.headers["Content-Type"] == "" {
				r.SetHeader("Content-Type", "application/json")
			}
			body = b
		}
	}

	timeout := time.Duration(r.client.cfg.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	cfg := fibercli.Config{
		Timeout: timeout,
	}
	if len(r.headers) > 0 {
		cfg.Header = r.headers
	}

	if r.method == http.MethodPost && body != nil {
		cfg.Body = body
	}

	var fr *fibercli.Response
	switch r.method {
	case http.MethodGet:
		fr, err = r.client.cli.Get(fullURL, cfg)
	case http.MethodPost:
		fr, err = r.client.cli.Post(fullURL, cfg)
	default:
		return nil, fmt.Errorf("method %q not implemented", r.method)
	}

	if err != nil {
		if r.trace {
			r.traceInfo.End = time.Now()
			r.traceInfo.Err = err
		}
		return nil, err
	}

	if r.trace {
		now := time.Now()
		r.traceInfo.FirstByte = now
		r.traceInfo.End = now
	}

	return responseFromFiber(fr, r), nil
}
