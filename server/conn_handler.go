package server

import (
	"io"
	"log"
	"net"

	"github.com/rxrav/ezcache-go/core"
	"github.com/rxrav/ezcache-go/core/cmd"
)

// ConnHandler manages a single client connection.
type ConnHandler struct {
	conn   net.Conn
	memory *core.Memory
}

func NewConnHandler(conn net.Conn, mem *core.Memory) *ConnHandler {
	return &ConnHandler{conn: conn, memory: mem}
}

// Handle runs two goroutines per client connection:
//   - reader: reads incoming commands, processes them, and pushes responses onto a channel
//   - writer: drains the response channel and writes bytes to the socket
//
// This decouples network I/O from command processing, enabling full pipelining:
// the reader can process the next command while the writer is still flushing the
// previous response to the OS buffer.
func (h *ConnHandler) Handle() {
	defer h.conn.Close()
	log.Printf("Client connected: %s", h.conn.RemoteAddr())

	// Buffered channel — allows the reader to get ahead of the writer by up to
	// 64 responses before it blocks, smoothing out write jitter.
	responses := make(chan string, 64)

	handler := cmd.NewCommandHandler(h.memory)
	buf := make([]byte, core.MaxBufferSize)

	// Writer goroutine: drains the response channel and writes to the socket.
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		for resp := range responses {
			if _, err := h.conn.Write([]byte(resp)); err != nil {
				log.Printf("Write error: %v", err)
				return
			}
		}
	}()

	// Reader loop (runs on the calling goroutine): reads commands and sends
	// processed responses to the writer via the channel.
	for {
		n, err := h.conn.Read(buf)
		if err != nil {
			if err != io.EOF {
				log.Printf("Read error: %v", err)
			}
			break
		}
		if n == 0 {
			continue
		}

		msg := string(buf[:n])
		resp, disconnect := handler.HandleCommand(msg)
		if disconnect {
			log.Println("Client requested disconnect")
			break
		}
		responses <- resp
	}

	// Signal the writer that no more responses are coming and wait for it to flush.
	close(responses)
	<-writerDone
}
