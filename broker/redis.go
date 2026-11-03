// Package broker implementa o cliente Redis (protocolo RESP nativo em Go puro) para
// filas distribuídas (KEDA) e Pub/Sub de eventos em tempo real, com fallback em memória.
package broker

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pedro/go-niceclip-pkg/models"
)

const (
	QueueJobsLegacy      = "niceclip:jobs:queue"
	QueueIngest          = "niceclip:queue:ingest"
	QueueAI              = "niceclip:queue:ai"
	QueueCurate          = "niceclip:queue:curate"
	QueueRender          = "niceclip:queue:render"
	ChannelEvents        = "niceclip:events"
	ChannelRenderResults = "niceclip:render:results"
	ChannelCancel        = "niceclip:jobs:cancel"
)

type CancelControlEvent struct {
	JobID  string `json:"job_id"`
	Action string `json:"action"` // "cancel" | "stop_live"
}

type QueueMessage struct {
	JobID   string                 `json:"job_id"`
	Payload map[string]interface{} `json:"payload"`
}

type Broker struct {
	redisAddr   string
	mu          sync.Mutex
	localQ      map[string]chan string
	localSubs   []chan models.JobProgressEvent
	stoppedJobs map[string]bool
}

func NewBroker(redisAddr string) *Broker {
	if redisAddr == "" {
		redisAddr = os.Getenv("REDIS_ADDR")
	}
	if redisAddr == "" {
		if url := os.Getenv("REDIS_URL"); url != "" {
			clean := strings.TrimPrefix(url, "redis://")
			if idx := strings.Index(clean, "/"); idx != -1 {
				clean = clean[:idx]
			}
			redisAddr = clean
		}
	}
	return &Broker{
		redisAddr:   redisAddr,
		localQ:      make(map[string]chan string),
		stoppedJobs: make(map[string]bool),
	}
}

func (b *Broker) IsRedisAvailable() bool {
	if b.redisAddr == "" {
		return false
	}
	conn, err := net.DialTimeout("tcp", b.redisAddr, 1500*time.Millisecond)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(1500 * time.Millisecond))
	if err := writeRESPCommand(conn, "PING"); err != nil {
		return false
	}
	r := bufio.NewReader(conn)
	resp, err := readRESPValue(r)
	return err == nil && (resp == "PONG" || resp == "+PONG")
}

func (b *Broker) QueueLength(queueName string) int {
	if queueName == "" {
		queueName = QueueJobsLegacy
	}
	if !b.IsRedisAvailable() {
		b.mu.Lock()
		ch, ok := b.localQ[queueName]
		b.mu.Unlock()
		if !ok {
			return 0
		}
		return len(ch)
	}
	conn, err := net.DialTimeout("tcp", b.redisAddr, 2*time.Second)
	if err != nil {
		return 0
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if err := writeRESPCommand(conn, "LLEN", queueName); err != nil {
		return 0
	}
	r := bufio.NewReader(conn)
	val, err := readRESPInt(r)
	if err != nil {
		return 0
	}
	return val
}

func (b *Broker) Enqueue(queueName, jobID string, payload map[string]interface{}) bool {
	if queueName == "" {
		queueName = QueueJobsLegacy
	}
	msgBytes, err := json.Marshal(QueueMessage{JobID: jobID, Payload: payload})
	if err != nil {
		return false
	}
	msgStr := string(msgBytes)

	if b.IsRedisAvailable() {
		conn, err := net.DialTimeout("tcp", b.redisAddr, 2*time.Second)
		if err == nil {
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
			if err := writeRESPCommand(conn, "RPUSH", queueName, msgStr); err == nil {
				r := bufio.NewReader(conn)
				if _, err := readRESPInt(r); err == nil {
					log.Printf("[broker] Job %s enfileirado em %s (Redis)", jobID, queueName)
					return true
				}
			}
		}
	}

	// Fallback em memória caso Redis esteja offline
	b.mu.Lock()
	ch, ok := b.localQ[queueName]
	if !ok {
		ch = make(chan string, 256)
		b.localQ[queueName] = ch
	}
	b.mu.Unlock()

	select {
	case ch <- msgStr:
		return true
	default:
		return false
	}
}

func (b *Broker) Pop(queueName string, timeoutSec int) (*QueueMessage, error) {
	if queueName == "" {
		queueName = QueueJobsLegacy
	}
	if b.IsRedisAvailable() {
		conn, err := net.DialTimeout("tcp", b.redisAddr, time.Duration(timeoutSec+3)*time.Second)
		if err == nil {
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(time.Duration(timeoutSec+3) * time.Second))
			if err := writeRESPCommand(conn, "BLPOP", queueName, strconv.Itoa(timeoutSec)); err == nil {
				r := bufio.NewReader(conn)
				items, err := readRESPArray(r)
				if err == nil && len(items) == 2 {
					var qm QueueMessage
					if err := json.Unmarshal([]byte(items[1]), &qm); err == nil {
						return &qm, nil
					}
				}
			}
		}
	}

	b.mu.Lock()
	ch, ok := b.localQ[queueName]
	if !ok {
		ch = make(chan string, 256)
		b.localQ[queueName] = ch
	}
	b.mu.Unlock()

	select {
	case raw := <-ch:
		var qm QueueMessage
		if err := json.Unmarshal([]byte(raw), &qm); err != nil {
			return nil, err
		}
		return &qm, nil
	case <-time.After(time.Duration(timeoutSec) * time.Second):
		return nil, nil
	}
}

func (b *Broker) PublishProgress(event models.JobProgressEvent) {
	payload, err := json.Marshal(event)
	if err != nil {
		return
	}

	if b.IsRedisAvailable() {
		conn, err := net.DialTimeout("tcp", b.redisAddr, 1500*time.Millisecond)
		if err == nil {
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(1500 * time.Millisecond))
			_ = writeRESPCommand(conn, "PUBLISH", ChannelEvents, string(payload))
		}
	}

	// Notifica assinantes locais no mesmo processo
	b.mu.Lock()
	subs := append([]chan models.JobProgressEvent{}, b.localSubs...)
	b.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- event:
		default:
		}
	}
}

func (b *Broker) SubscribeProgress(handler func(models.JobProgressEvent)) {
	localCh := make(chan models.JobProgressEvent, 128)
	b.mu.Lock()
	b.localSubs = append(b.localSubs, localCh)
	b.mu.Unlock()

	go func() {
		for ev := range localCh {
			handler(ev)
		}
	}()

	if b.redisAddr == "" {
		return
	}

	go func() {
		for {
			conn, err := net.DialTimeout("tcp", b.redisAddr, 3*time.Second)
			if err != nil {
				time.Sleep(3 * time.Second)
				continue
			}
			if err := writeRESPCommand(conn, "SUBSCRIBE", ChannelEvents); err != nil {
				conn.Close()
				time.Sleep(3 * time.Second)
				continue
			}
			r := bufio.NewReader(conn)
			for {
				arr, err := readRESPArray(r)
				if err != nil {
					conn.Close()
					break
				}
				if len(arr) == 3 && arr[0] == "message" {
					var ev models.JobProgressEvent
					if err := json.Unmarshal([]byte(arr[2]), &ev); err == nil {
						handler(ev)
					}
				}
			}
			time.Sleep(2 * time.Second)
		}
	}()
}

func (b *Broker) PublishRenderResult(ev models.RenderResultEvent) {
	payload, err := json.Marshal(ev)
	if err != nil {
		return
	}
	if b.IsRedisAvailable() {
		conn, err := net.DialTimeout("tcp", b.redisAddr, 1500*time.Millisecond)
		if err == nil {
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(1500 * time.Millisecond))
			_ = writeRESPCommand(conn, "PUBLISH", ChannelRenderResults, string(payload))
			_ = writeRESPCommand(conn, "RPUSH", "niceclip:render:res:"+ev.RenderID, string(payload))
			_ = writeRESPCommand(conn, "EXPIRE", "niceclip:render:res:"+ev.RenderID, "300")
		}
	}
}

func (b *Broker) WaitRenderResult(renderID string, timeoutSec int) (*models.RenderResultEvent, error) {
	if !b.IsRedisAvailable() {
		return nil, fmt.Errorf("redis indisponível para aguardar resultado de render")
	}
	key := "niceclip:render:res:" + renderID
	conn, err := net.DialTimeout("tcp", b.redisAddr, time.Duration(timeoutSec+5)*time.Second)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(time.Duration(timeoutSec+5) * time.Second))
	if err := writeRESPCommand(conn, "BLPOP", key, strconv.Itoa(timeoutSec)); err != nil {
		return nil, err
	}
	r := bufio.NewReader(conn)
	items, err := readRESPArray(r)
	if err != nil || len(items) < 2 {
		return nil, fmt.Errorf("timeout aguardando resultado de render %s", renderID)
	}
	var ev models.RenderResultEvent
	if err := json.Unmarshal([]byte(items[1]), &ev); err != nil {
		return nil, err
	}
	return &ev, nil
}

func (b *Broker) PublishCancel(jobID string, action string) {
	if action == "" {
		action = "cancel"
	}
	b.SetLiveStopFlag(jobID, action)
	ev := CancelControlEvent{JobID: jobID, Action: action}
	payload, err := json.Marshal(ev)
	if err != nil {
		return
	}
	if b.IsRedisAvailable() {
		conn, err := net.DialTimeout("tcp", b.redisAddr, 1500*time.Millisecond)
		if err == nil {
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(1500 * time.Millisecond))
			_ = writeRESPCommand(conn, "PUBLISH", ChannelCancel, string(payload))
		}
	}
}

func (b *Broker) SubscribeCancel(handler func(jobID, action string)) {
	if b.redisAddr == "" {
		return
	}
	go func() {
		for {
			conn, err := net.DialTimeout("tcp", b.redisAddr, 3*time.Second)
			if err != nil {
				time.Sleep(3 * time.Second)
				continue
			}
			if err := writeRESPCommand(conn, "SUBSCRIBE", ChannelCancel); err != nil {
				conn.Close()
				time.Sleep(3 * time.Second)
				continue
			}
			r := bufio.NewReader(conn)
			for {
				arr, err := readRESPArray(r)
				if err != nil {
					conn.Close()
					break
				}
				if len(arr) == 3 && arr[0] == "message" {
					var ev CancelControlEvent
					if err := json.Unmarshal([]byte(arr[2]), &ev); err == nil && ev.JobID != "" {
						handler(ev.JobID, ev.Action)
					}
				}
			}
			time.Sleep(2 * time.Second)
		}
	}()
}

func (b *Broker) SetLiveStopFlag(jobID, action string) {
	b.mu.Lock()
	b.stoppedJobs[jobID] = true
	b.mu.Unlock()
	if b.IsRedisAvailable() {
		conn, err := net.DialTimeout("tcp", b.redisAddr, 1500*time.Millisecond)
		if err == nil {
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(1500 * time.Millisecond))
			_ = writeRESPCommand(conn, "SET", "niceclip:live:stop:"+jobID, action, "EX", "3600")
		}
	}
}

func (b *Broker) GetLiveStopAction(jobID string) string {
	b.mu.Lock()
	stopped := b.stoppedJobs[jobID]
	b.mu.Unlock()
	if b.IsRedisAvailable() {
		conn, err := net.DialTimeout("tcp", b.redisAddr, 1500*time.Millisecond)
		if err == nil {
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(1500 * time.Millisecond))
			if err := writeRESPCommand(conn, "GET", "niceclip:live:stop:"+jobID); err == nil {
				r := bufio.NewReader(conn)
				if val, err := readRESPValue(r); err == nil && val != "" {
					return val
				}
			}
		}
	}
	if stopped {
		return "cancel"
	}
	return ""
}

// Helpers RESP (Redis Serialization Protocol)
func writeRESPCommand(w io.Writer, args ...string) error {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("*%d\r\n", len(args)))
	for _, arg := range args {
		sb.WriteString(fmt.Sprintf("$%d\r\n%s\r\n", len(arg), arg))
	}
	_, err := io.WriteString(w, sb.String())
	return err
}

func readRESPValue(r *bufio.Reader) (string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return "", err
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if len(line) == 0 {
		return "", fmt.Errorf("empty RESP line")
	}
	prefix := line[0]
	body := line[1:]
	switch prefix {
	case '+', ':':
		return body, nil
	case '-':
		return "", fmt.Errorf("redis error: %s", body)
	case '$':
		length, err := strconv.Atoi(body)
		if err != nil || length < 0 {
			return "", nil
		}
		buf := make([]byte, length+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", err
		}
		return string(buf[:length]), nil
	default:
		return line, nil
	}
}

func readRESPInt(r *bufio.Reader) (int, error) {
	val, err := readRESPValue(r)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(val)
}

func readRESPArray(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if len(line) == 0 || line[0] != '*' {
		return nil, fmt.Errorf("expected RESP array, got %s", line)
	}
	count, err := strconv.Atoi(line[1:])
	if err != nil || count <= 0 {
		return nil, nil
	}
	res := make([]string, 0, count)
	for i := 0; i < count; i++ {
		item, err := readRESPValue(r)
		if err != nil {
			return nil, err
		}
		res = append(res, item)
	}
	return res, nil
}

