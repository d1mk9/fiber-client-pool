package client

import (
	"context"
	"fiberclientpool/pkg/config"
	"time"

	fibercli "github.com/gofiber/fiber/v3/client"
)

type Client struct {
	cfg config.Config
	cli *fibercli.Client
}

func New(cfg config.Config) *Client {
	def := config.DefaultConfig()
	if cfg.TimeoutSeconds <= 0 {
		cfg.TimeoutSeconds = def.TimeoutSeconds
	}
	if cfg.RetryWaitMin <= 0 {
		cfg.RetryWaitMin = def.RetryWaitMin
	}
	if cfg.RetryWaitMax <= 0 || cfg.RetryWaitMax < cfg.RetryWaitMin {
		cfg.RetryWaitMax = cfg.RetryWaitMin
	}
	if cfg.MaxResponseSize <= 0 {
		cfg.MaxResponseSize = def.MaxResponseSize
	}
	return &Client{cfg: cfg, cli: fibercli.New()}
}

func (c *Client) R() *Request {
	return &Request{
		ctx:          context.Background(),
		client:       c,
		retryCount:   c.cfg.RetryCount,
		retryWaitMin: c.cfg.RetryWaitMin,
		retryWaitMax: c.cfg.RetryWaitMax,
	}
}

func (c *Client) SetRetryPolicy(count int, min, max time.Duration) *Client {
	if count < 0 {
		count = 0
	}
	if min <= 0 {
		min = 100 * time.Millisecond
	}
	if max < min {
		max = min
	}
	c.cfg.RetryCount = count
	c.cfg.RetryWaitMin = min
	c.cfg.RetryWaitMax = max
	return c
}

func (c *Client) Close() error {
	return nil
}
