package client

import (
	"fiberclientpool/pkg/config"

	fibercli "github.com/gofiber/fiber/v3/client"
)

type Client struct {
	cfg config.Config
	cli *fibercli.Client
}

func New(cfg config.Config) *Client {
	return &Client{
		cfg: cfg,
		cli: fibercli.New(),
	}
}

func (c *Client) Close() error {
	return nil
}

func (c *Client) R() *Request {
	return &Request{client: c}
}
