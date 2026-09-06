package main

import (
	"fmt"
	"log"

	"github.com/grouter/grouter/api"
	"github.com/grouter/grouter/config"
	"github.com/grouter/grouter/model"
	"github.com/grouter/grouter/relay"
)

func main() {
	if err := config.Load("env.toml"); err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	model.InitDB()
	relay.StartSandboxSessionSweeper()
	relay.StartBrowserRuntimeSweeper()

	r := api.SetupRouter()
	serveIntegrationSkills(r)
	serveWeb(r)
	addr := fmt.Sprintf("%s:%d", config.C.Server.Host, config.C.Server.Port)
	log.Printf("grouter starting on %s", addr)
	if err := r.Run(addr); err != nil {
		log.Fatalf("failed to start server: %v", err)
	}
}
