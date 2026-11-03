package broker

import (
	"bufio"
	"net"
	"time"
)

// HeartbeatPrefix é o prefixo das chaves Redis usadas para sinalizar que um worker está vivo.
const HeartbeatPrefix = "niceclip:heartbeat:"

const (
	heartbeatInterval = 5 * time.Second
	heartbeatTTLSec   = "15"
)

// StartHeartbeat publica periodicamente uma chave com TTL no Redis indicando que o
// serviço `name` está ativo. Se o processo morrer, a chave expira em ~15s.
func (b *Broker) StartHeartbeat(name string) {
	if b.redisAddr == "" || name == "" {
		return
	}
	beat := func() {
		conn, err := net.DialTimeout("tcp", b.redisAddr, 1500*time.Millisecond)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(1500 * time.Millisecond))
		if err := writeRESPCommand(conn, "SET", HeartbeatPrefix+name, time.Now().UTC().Format(time.RFC3339), "EX", heartbeatTTLSec); err != nil {
			return
		}
		_, _ = readRESPValue(bufio.NewReader(conn))
	}
	go func() {
		beat()
		t := time.NewTicker(heartbeatInterval)
		defer t.Stop()
		for range t.C {
			beat()
		}
	}()
}

// WorkersAlive verifica, para cada nome, se existe heartbeat recente no Redis.
func (b *Broker) WorkersAlive(names ...string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[n] = false
	}
	if b.redisAddr == "" || len(names) == 0 {
		return out
	}
	conn, err := net.DialTimeout("tcp", b.redisAddr, 1500*time.Millisecond)
	if err != nil {
		return out
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	r := bufio.NewReader(conn)
	for _, n := range names {
		if err := writeRESPCommand(conn, "EXISTS", HeartbeatPrefix+n); err != nil {
			return out
		}
		v, err := readRESPInt(r)
		if err != nil {
			return out
		}
		out[n] = v > 0
	}
	return out
}

