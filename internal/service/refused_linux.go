package service

import (
	"errors"
	"syscall"
)

func connectionRefused(e error) bool { return errors.Is(e, syscall.ECONNREFUSED) }
