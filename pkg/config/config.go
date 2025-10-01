package config

type Config struct {
	SizePool       int
	TimeoutSeconds int
}

func DefaultConfig() Config {
	return Config{
		SizePool:       8,
		TimeoutSeconds: 30,
	}
}
