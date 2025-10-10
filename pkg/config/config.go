package config

import "time"

type Config struct {
	SizePool        int
	TimeoutSeconds  int
	MaxResponseSize int

	RetryCount   int
	RetryWaitMin time.Duration
	RetryWaitMax time.Duration
}

func DefaultConfig() Config {
	return Config{
		SizePool:        8,
		TimeoutSeconds:  30,
		MaxResponseSize: 32 << 20,

		RetryCount:   0,
		RetryWaitMin: 100 * time.Millisecond,
		RetryWaitMax: time.Second,
	}
}
