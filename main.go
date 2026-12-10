// DSA Quest: a points-and-rewards tracker for DSA practice.
//
// One binary serves the API under /api and the built React app for every
// other path. The app is embedded from web/dist, so deploying needs only Go.
package main

import (
	"embed"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"strings"
	"time"

	"dsaquest/internal/api"
	"dsaquest/internal/lessons"
	"dsaquest/internal/store"
)

//go:embed all:web/dist
var webDist embed.FS

const minMCPToken = 32

func main() {
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")

	static, err := fs.Sub(webDist, "web/dist")
	if err != nil {
		log.Fatal(err)
	}

	var st *store.Store
	dsn := firstSet("DATABASE_URL", "POSTGRES_URL")
	if dsn == "" {
		log.Print("warning: DATABASE_URL is not set; the API will answer 503 until it is")
	} else if st, err = store.Open(dsn); err != nil {
		log.Fatal(err)
	}

	if err := lessons.Err(); err != nil {
		log.Printf("warning: theory lessons failed to load: %v", err)
	}

	password := os.Getenv("APP_PASSWORD")
	if password == "" {
		log.Print("warning: APP_PASSWORD is not set; nobody can log in until it is")
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	app := api.New(st, password, static)
	// The token is the only thing protecting /mcp, so a guessable one is refused.
	switch token := strings.TrimSpace(os.Getenv("MCP_TOKEN")); {
	case token == "":
		log.Print("MCP_TOKEN is not set; the MCP server is off")
	case len(token) < minMCPToken:
		log.Printf("warning: MCP_TOKEN is shorter than %d characters, so the MCP server is off; make one with: openssl rand -hex 32", minMCPToken)
	default:
		app.SetMCPToken(token)
	}

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           app.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("DSA Quest listening on :%s", port)
	log.Fatal(srv.ListenAndServe())
}

func firstSet(keys ...string) string {
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}
