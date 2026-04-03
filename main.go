package main

import (
	"log"

	"github.com/rxrav/ezcache-go/server"
)

func main() {
	s := server.NewEzCacheServer()
	if err := s.Start(); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}
