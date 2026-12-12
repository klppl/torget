package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
)

// defaultPort is used when the listen address names no port.
const defaultPort = "8080"

// listenPort returns the port of a listen address such as ":8080",
// "0.0.0.0:9000" or "[::1]:80". The host part is ignored. An empty address,
// or one without a port, gives defaultPort.
func listenPort(listen string) (string, error) {
	if listen == "" {
		return defaultPort, nil
	}
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "", fmt.Errorf("listen %q: %w", listen, err)
	}
	if port == "" {
		return defaultPort, nil
	}
	n, err := net.LookupPort("tcp", port) // also accepts service names like "http"
	if err != nil {
		return "", fmt.Errorf("listen %q: %w", listen, err)
	}
	if n == 0 {
		return "", fmt.Errorf("listen %q: port 0 is not checkable", listen)
	}
	return strconv.Itoa(n), nil
}

// checkHealth GETs url and returns nil only on 200 OK.
func checkHealth(c *http.Client, url string) error {
	resp, err := c.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return nil
}
