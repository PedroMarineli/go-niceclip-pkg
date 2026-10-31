// Package ws implementa um servidor e Hub WebSocket RFC 6455 nativo em Go puro
// (zero dependências externas) para streaming de eventos de progresso em tempo real.
package ws

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"

	"github.com/pedro/go-niceclip-pkg/models"
)

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

type ClientConn struct {
	conn net.Conn
	rw   *bufio.ReadWriter
	mu   sync.Mutex
}

func Upgrade(w http.ResponseWriter, r *http.Request) (*ClientConn, error) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		http.Error(w, "Expected WebSocket Upgrade", http.StatusBadRequest)
		return nil, fmt.Errorf("not a websocket handshake")
	}
	key := r.Header.Get("Sec-WebSocket-Key")
	if key == "" {
		http.Error(w, "Missing Sec-WebSocket-Key", http.StatusBadRequest)
		return nil, fmt.Errorf("missing Sec-WebSocket-Key")
	}

	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "WebSocket Hijacking not supported", http.StatusInternalServerError)
		return nil, fmt.Errorf("hijacking not supported")
	}

	conn, rw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}

	h := sha1.New()
	h.Write([]byte(key + wsGUID))
	acceptKey := base64.StdEncoding.EncodeToString(h.Sum(nil))

	response := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + acceptKey + "\r\n\r\n"

	if _, err := rw.WriteString(response); err != nil {
		conn.Close()
		return nil, err
	}
	if err := rw.Flush(); err != nil {
		conn.Close()
		return nil, err
	}

	return &ClientConn{conn: conn, rw: rw}, nil
}

func (c *ClientConn) WriteText(msg string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	data := []byte(msg)
	length := len(data)

	// FIN bit (0x80) + Text opcode (0x01) = 0x81
	header := []byte{0x81}
	if length <= 125 {
		header = append(header, byte(length))
	} else if length <= 65535 {
		header = append(header, 126, byte(length>>8), byte(length&0xff))
	} else {
		header = append(header, 127)
		lenBytes := make([]byte, 8)
		binary.BigEndian.PutUint64(lenBytes, uint64(length))
		header = append(header, lenBytes...)
	}

	if _, err := c.rw.Write(header); err != nil {
		return err
	}
	if _, err := c.rw.Write(data); err != nil {
		return err
	}
	return c.rw.Flush()
}

func (c *ClientConn) ReadText() (string, error) {
	head := make([]byte, 2)
	if _, err := io.ReadFull(c.rw, head); err != nil {
		return "", err
	}
	opcode := head[0] & 0x0f
	if opcode == 0x08 {
		return "", io.EOF // Close frame
	}
	masked := (head[1] & 0x80) != 0
	payloadLen := int64(head[1] & 0x7f)

	if payloadLen == 126 {
		ext := make([]byte, 2)
		if _, err := io.ReadFull(c.rw, ext); err != nil {
			return "", err
		}
		payloadLen = int64(binary.BigEndian.Uint16(ext))
	} else if payloadLen == 127 {
		ext := make([]byte, 8)
		if _, err := io.ReadFull(c.rw, ext); err != nil {
			return "", err
		}
		payloadLen = int64(binary.BigEndian.Uint64(ext))
	}

	var maskKey []byte
	if masked {
		maskKey = make([]byte, 4)
		if _, err := io.ReadFull(c.rw, maskKey); err != nil {
			return "", err
		}
	}

	payload := make([]byte, payloadLen)
	if _, err := io.ReadFull(c.rw, payload); err != nil {
		return "", err
	}

	if masked {
		for i := range payload {
			payload[i] ^= maskKey[i%4]
		}
	}

	if opcode == 0x09 {
		// Responde Ping frame com Pong
		_ = c.writePong(payload)
		return "ping", nil
	}

	return string(payload), nil
}

func (c *ClientConn) writePong(payload []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	header := []byte{0x8A, byte(len(payload))}
	_, _ = c.rw.Write(header)
	_, _ = c.rw.Write(payload)
	return c.rw.Flush()
}

func (c *ClientConn) Close() error {
	return c.conn.Close()
}

// Hub gerencia conexões WebSocket agrupadas por job_id.
type Hub struct {
	mu      sync.RWMutex
	clients map[string]map[*ClientConn]struct{}
}

func NewHub() *Hub {
	return &Hub{
		clients: make(map[string]map[*ClientConn]struct{}),
	}
}

func (h *Hub) Register(jobID string, client *ClientConn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.clients[jobID]; !ok {
		h.clients[jobID] = make(map[*ClientConn]struct{})
	}
	h.clients[jobID][client] = struct{}{}
}

func (h *Hub) Unregister(jobID string, client *ClientConn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if conns, ok := h.clients[jobID]; ok {
		delete(conns, client)
		if len(conns) == 0 {
			delete(h.clients, jobID)
		}
	}
	_ = client.Close()
}

// GlobalChannel é o canal especial que recebe TODOS os eventos de todos os jobs/renders
// (usado pelo painel de monitoramento em tempo real do estúdio).
const GlobalChannel = "*"

func (h *Hub) Broadcast(event models.JobProgressEvent) {
	payload, err := json.Marshal(event)
	if err != nil {
		return
	}
	msg := string(payload)

	for _, channel := range []string{event.JobID, GlobalChannel} {
		h.mu.RLock()
		connsMap, ok := h.clients[channel]
		if !ok {
			h.mu.RUnlock()
			continue
		}
		conns := make([]*ClientConn, 0, len(connsMap))
		for c := range connsMap {
			conns = append(conns, c)
		}
		h.mu.RUnlock()

		for _, c := range conns {
			if err := c.WriteText(msg); err != nil {
				h.Unregister(channel, c)
			}
		}
	}
}

// ClientCount retorna o total de conexões WebSocket ativas.
func (h *Hub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	n := 0
	for _, m := range h.clients {
		n += len(m)
	}
	return n
}

