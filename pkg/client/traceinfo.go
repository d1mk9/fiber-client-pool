package client

import "time"

type TraceInfo struct {
	Start     time.Time
	FirstByte time.Time
	End       time.Time
	Err       error
}
