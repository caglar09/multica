package main

import (
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/multica-ai/multica/server/internal/projectorchestration"
)

func main() {
	if os.Getenv("MULTICA_QUALITY_GATE_ENABLED") != "true" {
		log.Fatal("MULTICA_QUALITY_GATE_ENABLED must be exactly true")
	}
	handler, err := projectorchestration.NewQualityGateWebhookHandler(projectorchestration.QualityGateWebhookServerConfig{
		BearerToken:    os.Getenv("MULTICA_AUTONOMOUS_WEBHOOK_BEARER_TOKEN"),
		RepositoryRoot: os.Getenv("MULTICA_QUALITY_GATE_REPOSITORY_ROOT"),
		ScratchRoot:    os.Getenv("MULTICA_QUALITY_GATE_SCRATCH_ROOT"),
	})
	if err != nil {
		log.Fatal(err)
	}
	port := strings.TrimSpace(os.Getenv("MULTICA_QUALITY_GATE_PORT"))
	if port == "" {
		port = "8090"
	}
	server := &http.Server{
		Addr:              ":" + port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      5 * time.Minute,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	log.Fatal(server.ListenAndServe())
}
