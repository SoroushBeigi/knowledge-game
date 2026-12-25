package localtestui

import (
	_ "embed"
	"net"

	"github.com/labstack/echo/v5"
)

//go:embed localtest.html
var localTestPage string

func LocalTest(c *echo.Context) error {
	host, _, err := net.SplitHostPort(c.Request().RemoteAddr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return echo.NewHTTPError(404, "not found")
	}
	return c.HTML(200, localTestPage)
}
