package client

import (
	"fmt"
	"io"
	"net"
	"time"
)

// TestClient is a simple TCP client for testing the EzCache server.
type TestClient struct {
	Name string
	Host string
	Port int
	conn net.Conn
}

func NewTestClient(name string) *TestClient {
	return &TestClient{Name: name, Host: "127.0.0.1", Port: 6379}
}

func NewTestClientAt(name, host string, port int) *TestClient {
	return &TestClient{Name: name, Host: host, Port: port}
}

// TryConnect attempts to connect up to 3 times with 500ms delay between attempts.
func (c *TestClient) TryConnect() error {
	addr := net.JoinHostPort(c.Host, fmt.Sprintf("%d", c.Port))
	for i := 1; i <= 3; i++ {
		conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
		if err == nil {
			c.conn = conn
			return nil
		}
		if i == 3 {
			return fmt.Errorf("max connection attempts exceeded for client %s: %w", c.Name, err)
		}
		time.Sleep(500 * time.Millisecond)
	}
	return nil
}

// Send writes a RESP2-encoded message and reads the response.
func (c *TestClient) Send(message string) (string, error) {
	if _, err := c.conn.Write([]byte(message)); err != nil {
		return "", fmt.Errorf("client %s send error: %w", c.Name, err)
	}

	buf := make([]byte, 4096)
	n, err := c.conn.Read(buf)
	if err != nil && err != io.EOF {
		return "", fmt.Errorf("client %s read error: %w", c.Name, err)
	}
	return string(buf[:n]), nil
}

// Disconnect closes the connection.
func (c *TestClient) Disconnect() {
	if c.conn != nil {
		c.conn.Close()
	}
}
