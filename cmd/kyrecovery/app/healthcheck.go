package app

import (
	"flag"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"time"
)

// healthcheck is the image's HEALTHCHECK: the runtime image has no shell or wget, so the
// binary asks its own /healthz on loopback. Anything but 200 is a failure.
func healthcheck(args []string) error {
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	port := fs.Int("port", 8095, "port serve listens on")
	if err := fs.Parse(args); err != nil {
		return err
	}
	client := http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{}} // no proxy
	resp, err := client.Get("http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(*port)) + "/healthz")
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz: %s", resp.Status)
	}
	return nil
}
