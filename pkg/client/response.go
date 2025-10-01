package client

import (
	"net/http"

	fibercli "github.com/gofiber/fiber/v3/client"
)

type Response struct {
	StatusCode int
	Body       []byte
	Request    *Request
	Headers    http.Header
}

func (r *Response) Header(key string) string {
	return r.Headers.Get(key)

}

func responseFromFiber(fr *fibercli.Response, req *Request) *Response {
	hdrs := http.Header{}
	for k, v := range fr.Headers() {
		for _, vv := range v {
			hdrs.Add(k, vv)
		}
	}
	return &Response{
		StatusCode: fr.StatusCode(),
		Body:       fr.Body(),
		Request:    req,
		Headers:    hdrs,
	}
}
