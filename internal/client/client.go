// Package client is a small client for the player protocol. It uses one
// connection and makes one call at a time.
package client

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/atamanahmet/lumadeck-hifi/internal/protocol"
)

const maxLine = 1 << 20

// Client is one connection to the service.
type Client struct {
	conn    net.Conn
	sc      *bufio.Scanner
	seq     int
	timeout time.Duration
}

// Dial connects to the socket. The timeout limits the connect and each call.
func Dial(path string, timeout time.Duration) (*Client, error) {
	conn, err := net.DialTimeout("unix", path, timeout)
	if err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 0, 64<<10), maxLine)
	return &Client{conn: conn, sc: sc, timeout: timeout}, nil
}

// Close closes the connection.
func (c *Client) Close() error {
	return c.conn.Close()
}

// Call sends one request and waits for its reply. A failed reply comes back as
// a *protocol.Error. Events that arrive meanwhile are skipped. When result is
// not nil, the result of the reply is decoded into it.
func (c *Client) Call(cmd string, args any, result any) error {
	c.seq++
	id := strconv.Itoa(c.seq)
	b, err := protocol.EncodeRequest(id, cmd, args)
	if err != nil {
		return err
	}
	c.conn.SetDeadline(time.Now().Add(c.timeout))
	if _, err := c.conn.Write(b); err != nil {
		return err
	}
	for {
		m, _, err := c.read()
		if err != nil {
			return err
		}
		if m.IsEvent() {
			continue
		}
		if m.ID != nil && *m.ID != id {
			continue
		}
		if !m.OK {
			if m.Error == nil {
				return errors.New("the service sent a failed reply without an error")
			}
			return m.Error
		}
		if result != nil {
			if err := json.Unmarshal(m.Result, result); err != nil {
				return fmt.Errorf("unexpected result: %w", err)
			}
		}
		return nil
	}
}

// Next waits without a time limit for the next line from the service and
// returns it parsed and as received. Use it after subscribing.
func (c *Client) Next() (protocol.Message, []byte, error) {
	c.conn.SetDeadline(time.Time{})
	return c.read()
}

func (c *Client) read() (protocol.Message, []byte, error) {
	for c.sc.Scan() {
		line := c.sc.Bytes()
		if len(line) == 0 {
			continue
		}
		m, err := protocol.ParseMessage(line)
		if err != nil {
			return protocol.Message{}, nil, err
		}
		return m, append([]byte(nil), line...), nil
	}
	if err := c.sc.Err(); err != nil {
		return protocol.Message{}, nil, err
	}
	return protocol.Message{}, nil, errors.New("connection closed by the service")
}
