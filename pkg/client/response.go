package client

import (
	"net/http"
)

type Response struct {
	StatusCode int
	Body       []byte
	Request    *Request
	Headers    http.Header
}

func (r *Response) Header(key string) string {
	if r == nil || r.Headers == nil {
		return ""
	}
	return r.Headers.Get(key)
}

func (r *Response) String() string {
	if r == nil {
		return "nil"
	}
	return string(r.Body)
}
