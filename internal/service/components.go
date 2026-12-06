package service

import (
	"aigateway/internal/components"
	"context"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"time"
)

// OpenComponent never treats a listening port as proof of identity. An occupied
// endpoint or matching process suppresses launch to avoid duplicate instances.
// This is an activation request, not ownership of the external app process.
func OpenComponent(ctx context.Context, app components.App, target, base string) (string, error) {
	c, e := components.CheckUserTarget(app, target)
	if e != nil {
		return "", e
	}
	u, e := url.Parse(base)
	if e != nil || u.Scheme != "http" || u.User != nil || u.Path != "/v1" || u.RawQuery != "" || u.Fragment != "" || (u.Hostname() != "127.0.0.1" && u.Hostname() != "::1") || u.Port() == "" {
		return "", fmt.Errorf("invalid literal loopback endpoint")
	}
	port, e := strconv.Atoi(u.Port())
	if e != nil || port < 1 || port > 65535 {
		return "", fmt.Errorf("invalid endpoint port")
	}
	d := net.Dialer{Timeout: 500 * time.Millisecond}
	conn, e := d.DialContext(ctx, "tcp", u.Host)
	if e == nil {
		conn.Close()
		return "Порт уже занят; запуск пропущен. Проверьте API.", nil
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if !connectionRefused(e) {
		return "", fmt.Errorf("endpoint state not confirmed: %w", e)
	}
	if busy, e := components.IsRunning(c); e != nil {
		return "", e
	} else if busy {
		return "Процесс уже работает; запуск пропущен.", nil
	}
	if e = components.Open(c); e != nil {
		return "", e
	}
	return "Запрос на запуск передан Windows; готовность API проверяется отдельно.", nil
}
