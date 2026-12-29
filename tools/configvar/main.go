package main

import (
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/agent-smith/internal/config"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintf(os.Stderr, "usage: %s <host|port|base-url|app.name>\n", os.Args[0])
		os.Exit(2)
	}

	configPath := os.Getenv("CONFIG_PATH")
	if configPath == "" {
		configPath = config.DefaultConfigPath
	}

	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config: %v\n", err)
		os.Exit(1)
	}

	host, port := splitAddr(cfg.Server.Addr)

	switch os.Args[1] {
	case "host":
		fmt.Print(host)
	case "port":
		fmt.Print(port)
	case "base-url":
		fmt.Printf("http://%s:%s", host, port)
	case "app.name":
		fmt.Print(cfg.App.Name)
	default:
		fmt.Fprintf(os.Stderr, "unknown key %q\n", os.Args[1])
		os.Exit(2)
	}
}

func splitAddr(addr string) (host, port string) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		if strings.HasPrefix(addr, ":") {
			return "localhost", strings.TrimPrefix(addr, ":")
		}
		return "localhost", "8081"
	}
	if host == "" {
		host = "localhost"
	}
	return host, port
}
