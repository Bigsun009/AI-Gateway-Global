package checkpoint

import (
	"aigateway/internal/durable"
	"os"
)

func lockExclusive(f *os.File) error { return durable.LockExclusive(f) }
