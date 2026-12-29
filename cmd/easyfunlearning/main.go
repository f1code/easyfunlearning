package main

import (
	"log"
	"net/http"
	"os"
	"time"
	_ "time/tzdata" // a minimal image has no timezone database

	"github.com/f1code/easyfunlearning/internal/settings"
	"github.com/f1code/easyfunlearning/internal/store"
	"github.com/f1code/easyfunlearning/internal/web"
)

func main() {
	cfg, err := settings.FromEnv(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("starting on :%s", cfg.Port)
	log.Fatal(http.ListenAndServe(":"+cfg.Port, web.New(cfg, st, time.Now)))
}
