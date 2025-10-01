package pool

import (
	"sync"

	"fiberclientpool/pkg/client"
	"fiberclientpool/pkg/config"
	"fiberclientpool/pkg/rr"
)

type ClientPool struct {
	clients   []*client.Client
	spin      rr.RR
	closeOnce sync.Once
}

func New(cfg config.Config) *ClientPool {
	size := cfg.SizePool
	if size <= 0 {
		size = config.DefaultConfig().SizePool
	}

	clients := make([]*client.Client, size)
	for i := 0; i < size; i++ {
		clients[i] = client.New(cfg)
	}

	return &ClientPool{clients: clients}
}

func (p *ClientPool) Close() error {
	p.closeOnce.Do(func() {
		for _, c := range p.clients {
			_ = c.Close()
		}
	})
	return nil
}

func (p *ClientPool) R() *client.Request {
	i := p.spin.Next(len(p.clients))
	return p.clients[i].R()
}
