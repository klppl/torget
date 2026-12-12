// Command salla is a self-hosted news aggregator that deduplicates front-page
// items across several sites.
//
// FOUNDATION STUB: wiring is done by the coordinator after the workers merge.
package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"

	"github.com/klppl/torget/internal/config"
)

func main() {
	cfgPath := flag.String("config", "salla.toml", "path to config file (optional)")
	flag.Parse()
	cfg, err := config.Load(*cfgPath, false)
	if err != nil {
		slog.Error("config", "err", err)
		os.Exit(1)
	}
	fmt.Printf("%+v\n", cfg)
}
