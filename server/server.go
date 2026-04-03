package server

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"sync"

	"github.com/rxrav/ezcache-go/core"
)

const (
	Port    = 6379
	Version = "1.0"
)

// EzCacheServer is the main TCP server.
type EzCacheServer struct {
	memory   *core.Memory
	listener net.Listener
	mu       sync.Mutex
	clients  []net.Conn
	quit     chan struct{}
}

func NewEzCacheServer() *EzCacheServer {
	s := &EzCacheServer{
		memory: core.NewMemory(),
		quit:   make(chan struct{}),
	}
	s.restoreDB()
	return s
}

func (s *EzCacheServer) restoreDB() {
	data, err := os.ReadFile(core.DatFileNameAtCurrPath)
	if err != nil {
		if os.IsNotExist(err) {
			log.Println("Backup file not found, nothing to restore")
			return
		}
		log.Printf("Error reading backup file: %v", err)
		return
	}

	parts := strings.SplitN(string(data), core.Separator, 2)
	if len(parts) != 2 {
		log.Println("Backup file malformed, skipping restore")
		return
	}

	// Unmarshal main memory and expiry metadata concurrently — fully independent.
	var (
		memMap map[string]*core.ValueWrapper
		expMap map[string]*core.ExpiryMetadata
		memErr error
		expErr error
		wg     sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		memErr = json.Unmarshal([]byte(parts[0]), &memMap)
	}()
	go func() {
		defer wg.Done()
		expErr = json.Unmarshal([]byte(parts[1]), &expMap)
	}()
	wg.Wait()

	if memErr != nil {
		log.Printf("Error unmarshalling memory: %v", memErr)
		return
	}
	if expErr != nil {
		log.Printf("Error unmarshalling expiry metadata: %v", expErr)
		return
	}

	s.memory.SetMainMemory(memMap)
	s.memory.SetExpiryMetadata(expMap)
	log.Println("Data restored from backup file")
}

// Start begins listening for connections and blocks until the server is stopped.
func (s *EzCacheServer) Start() error {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", Port))
	if err != nil {
		return err
	}
	s.listener = ln
	log.Printf("EzCache server v%s started on port %d", Version, Port)

	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-s.quit:
				return nil
			default:
				log.Printf("Accept error: %v", err)
				continue
			}
		}
		s.mu.Lock()
		s.clients = append(s.clients, conn)
		s.mu.Unlock()

		go func(c net.Conn) {
			NewConnHandler(c, s.memory).Handle()
		}(conn)
	}
}

// Stop shuts down the server gracefully.
func (s *EzCacheServer) Stop() {
	close(s.quit)
	if s.listener != nil {
		s.listener.Close()
	}
	s.mu.Lock()
	clients := s.clients
	s.mu.Unlock()

	// Close all client connections concurrently.
	var wg sync.WaitGroup
	for _, c := range clients {
		wg.Add(1)
		go func(conn net.Conn) {
			defer wg.Done()
			conn.Close()
		}(c)
	}
	wg.Wait()
}
