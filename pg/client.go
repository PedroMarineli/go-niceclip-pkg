// Package pg implementa um cliente PostgreSQL v3 Wire Protocol nativo em Go puro
// (zero dependências externas / zero CGO) com suporte completo a Trust, Cleartext,
// MD5 e SCRAM-SHA-256 (padrão do postgres:16-alpine), tipos JSONB e reconexão automática.
package pg

import (
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Config struct {
	Host     string
	Port     string
	User     string
	Password string
	Database string
}

func ParseDatabaseURL(rawURL string) Config {
	if rawURL == "" {
		rawURL = os.Getenv("DATABASE_URL")
	}
	if rawURL == "" {
		rawURL = "postgres://niceclip:" + os.Getenv("POSTGRES_PASSWORD") + "@localhost:5432/niceclip_v4?sslmode=disable"
	}
	cfg := Config{
		Host:     "localhost",
		Port:     "5432",
		User:     "niceclip",
		Password: os.Getenv("POSTGRES_PASSWORD"),
		Database: "niceclip_v4",
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return cfg
	}
	if u.Hostname() != "" {
		cfg.Host = u.Hostname()
	}
	if u.Port() != "" {
		cfg.Port = u.Port()
	}
	if u.User != nil {
		if u.User.Username() != "" {
			cfg.User = u.User.Username()
		}
		if pass, ok := u.User.Password(); ok {
			cfg.Password = pass
		}
	}
	dbName := strings.TrimPrefix(u.Path, "/")
	if dbName != "" {
		cfg.Database = dbName
	}
	return cfg
}

type Client struct {
	cfg  Config
	mu   sync.Mutex
	conn net.Conn
}

func Connect(rawURL string, maxWait time.Duration) (*Client, error) {
	cfg := ParseDatabaseURL(rawURL)
	c := &Client{cfg: cfg}
	deadline := time.Now().Add(maxWait)
	var lastErr error
	for {
		if err := c.dialAndHandshake(); err == nil {
			return c, nil
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(800 * time.Millisecond)
	}
	return nil, fmt.Errorf("falha ao conectar ao PostgreSQL em %s:%s/%s: %w", cfg.Host, cfg.Port, cfg.Database, lastErr)
}

func (c *Client) Addr() string {
	return fmt.Sprintf("%s:%s/%s", c.cfg.Host, c.cfg.Port, c.cfg.Database)
}

func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		err := c.conn.Close()
		c.conn = nil
		return err
	}
	return nil
}

func (c *Client) Ping() error {
	_, err := c.Query("SELECT 1;")
	return err
}

func (c *Client) dialAndHandshake() error {
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
	addr := net.JoinHostPort(c.cfg.Host, c.cfg.Port)
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))

	// StartupMessage (Protocol v3.0 = 196608)
	var startup bytes.Buffer
	_ = binary.Write(&startup, binary.BigEndian, int32(196608))
	writeCString(&startup, "user")
	writeCString(&startup, c.cfg.User)
	writeCString(&startup, "database")
	writeCString(&startup, c.cfg.Database)
	writeCString(&startup, "client_encoding")
	writeCString(&startup, "UTF8")
	startup.WriteByte(0)

	var frame bytes.Buffer
	_ = binary.Write(&frame, binary.BigEndian, int32(startup.Len()+4))
	frame.Write(startup.Bytes())

	if _, err := conn.Write(frame.Bytes()); err != nil {
		_ = conn.Close()
		return err
	}

	var scramState *scramSession
	for {
		typ, payload, err := readMessage(conn)
		if err != nil {
			_ = conn.Close()
			return err
		}
		switch typ {
		case 'R':
			if len(payload) < 4 {
				_ = conn.Close()
				return fmt.Errorf("mensagem de autenticação curta")
			}
			authType := int32(binary.BigEndian.Uint32(payload[:4]))
			switch authType {
			case 0:
				// Auth OK, aguarda ReadyForQuery ('Z')
			case 3:
				// CleartextPassword
				var pw bytes.Buffer
				writeCString(&pw, c.cfg.Password)
				if err := writeFrontendMsg(conn, 'p', pw.Bytes()); err != nil {
					_ = conn.Close()
					return err
				}
			case 5:
				// MD5Password
				if len(payload) < 8 {
					_ = conn.Close()
					return fmt.Errorf("salt MD5 ausente")
				}
				salt := payload[4:8]
				h1 := md5.Sum([]byte(c.cfg.Password + c.cfg.User))
				h1Hex := hex.EncodeToString(h1[:])
				h2Input := append([]byte(h1Hex), salt...)
				h2 := md5.Sum(h2Input)
				md5Pass := "md5" + hex.EncodeToString(h2[:])
				var pw bytes.Buffer
				writeCString(&pw, md5Pass)
				if err := writeFrontendMsg(conn, 'p', pw.Bytes()); err != nil {
					_ = conn.Close()
					return err
				}
			case 10:
				// AuthenticationSASL (SCRAM-SHA-256)
				scramState = newScramSession(c.cfg.User, c.cfg.Password)
				clientFirst := scramState.clientFirstMessage()
				var saslInit bytes.Buffer
				writeCString(&saslInit, "SCRAM-SHA-256")
				_ = binary.Write(&saslInit, binary.BigEndian, int32(len(clientFirst)))
				saslInit.WriteString(clientFirst)
				if err := writeFrontendMsg(conn, 'p', saslInit.Bytes()); err != nil {
					_ = conn.Close()
					return err
				}
			case 11:
				// AuthenticationSASLContinue
				if scramState == nil {
					_ = conn.Close()
					return fmt.Errorf("estado SCRAM não inicializado")
				}
				serverFirst := string(payload[4:])
				clientFinal, err := scramState.clientFinalMessage(serverFirst)
				if err != nil {
					_ = conn.Close()
					return err
				}
				if err := writeFrontendMsg(conn, 'p', []byte(clientFinal)); err != nil {
					_ = conn.Close()
					return err
				}
			case 12:
				// AuthenticationSASLFinal
			default:
				_ = conn.Close()
				return fmt.Errorf("tipo de autenticação PostgreSQL não suportado: %d", authType)
			}
		case 'E':
			_ = conn.Close()
			return parseErrorResponse(payload)
		case 'Z':
			_ = conn.SetDeadline(time.Time{})
			c.conn = conn
			return nil
		default:
			// Ignora 'S' (ParameterStatus), 'K' (BackendKeyData), 'N' (NoticeResponse)
		}
	}
}

type Row map[string]string

func (c *Client) Exec(sql string) error {
	_, err := c.Query(sql)
	return err
}

func (c *Client) Query(sql string) ([]Row, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	rows, err := c.queryLocked(sql)
	if err != nil {
		// Tenta reconectar 1 vez caso a conexão TCP tenha sido fechada
		if reconnErr := c.dialAndHandshake(); reconnErr == nil {
			return c.queryLocked(sql)
		}
	}
	return rows, err
}

func (c *Client) queryLocked(sql string) ([]Row, error) {
	if c.conn == nil {
		if err := c.dialAndHandshake(); err != nil {
			return nil, err
		}
	}
	_ = c.conn.SetDeadline(time.Now().Add(30 * time.Second))
	defer c.conn.SetDeadline(time.Time{})

	var qBuf bytes.Buffer
	writeCString(&qBuf, sql)
	if err := writeFrontendMsg(c.conn, 'Q', qBuf.Bytes()); err != nil {
		_ = c.conn.Close()
		c.conn = nil
		return nil, err
	}

	var colNames []string
	var rows []Row
	var queryErr error

	for {
		typ, payload, err := readMessage(c.conn)
		if err != nil {
			_ = c.conn.Close()
			c.conn = nil
			return nil, err
		}
		switch typ {
		case 'T':
			// RowDescription
			if len(payload) >= 2 {
				numCols := int(binary.BigEndian.Uint16(payload[:2]))
				colNames = make([]string, 0, numCols)
				pos := 2
				for i := 0; i < numCols && pos < len(payload); i++ {
					end := bytes.IndexByte(payload[pos:], 0)
					if end < 0 {
						break
					}
					colNames = append(colNames, string(payload[pos:pos+end]))
					pos += end + 1 + 18 // pula metadados fixos da coluna (tableOID..formatCode)
				}
			}
		case 'D':
			// DataRow
			if len(payload) >= 2 {
				numCols := int(binary.BigEndian.Uint16(payload[:2]))
				pos := 2
				row := make(Row, numCols)
				for i := 0; i < numCols && pos+4 <= len(payload); i++ {
					colLen := int(int32(binary.BigEndian.Uint32(payload[pos : pos+4])))
					pos += 4
					colName := fmt.Sprintf("col_%d", i)
					if i < len(colNames) {
						colName = colNames[i]
					}
					if colLen < 0 {
						row[colName] = ""
					} else if pos+colLen <= len(payload) {
						row[colName] = string(payload[pos : pos+colLen])
						pos += colLen
					}
				}
				rows = append(rows, row)
			}
		case 'E':
			queryErr = parseErrorResponse(payload)
		case 'Z':
			return rows, queryErr
		default:
			// 'C' (CommandComplete), 'I' (EmptyQueryResponse), 'N' (Notice)
		}
	}
}

// Helpers de formatação segura de literais SQL e JSONB
func QuoteLiteral(s string) string {
	clean := strings.ReplaceAll(s, "\x00", "")
	escaped := strings.ReplaceAll(clean, "'", "''")
	return "'" + escaped + "'"
}

func QuoteNullableString(s *string) string {
	if s == nil {
		return "NULL"
	}
	return QuoteLiteral(*s)
}

func QuoteNullableFloat(f *float64) string {
	if f == nil {
		return "NULL"
	}
	return strconv.FormatFloat(*f, 'f', -1, 64)
}

func QuoteJSONB(v interface{}) string {
	if v == nil {
		return "NULL"
	}
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return "NULL"
	}
	return QuoteLiteral(string(b)) + "::jsonb"
}

func writeCString(buf *bytes.Buffer, s string) {
	buf.WriteString(s)
	buf.WriteByte(0)
}

func writeFrontendMsg(w io.Writer, typ byte, payload []byte) error {
	var buf bytes.Buffer
	buf.WriteByte(typ)
	_ = binary.Write(&buf, binary.BigEndian, int32(len(payload)+4))
	buf.Write(payload)
	_, err := w.Write(buf.Bytes())
	return err
}

func readMessage(r io.Reader) (byte, []byte, error) {
	header := make([]byte, 5)
	if _, err := io.ReadFull(r, header); err != nil {
		return 0, nil, err
	}
	typ := header[0]
	length := int(int32(binary.BigEndian.Uint32(header[1:5]))) - 4
	if length < 0 {
		return typ, nil, fmt.Errorf("comprimento de mensagem PostgreSQL inválido: %d", length)
	}
	payload := make([]byte, length)
	if length > 0 {
		if _, err := io.ReadFull(r, payload); err != nil {
			return typ, nil, err
		}
	}
	return typ, payload, nil
}

func parseErrorResponse(payload []byte) error {
	var parts []string
	pos := 0
	for pos < len(payload) {
		fieldType := payload[pos]
		pos++
		if fieldType == 0 {
			break
		}
		end := bytes.IndexByte(payload[pos:], 0)
		if end < 0 {
			break
		}
		val := string(payload[pos : pos+end])
		pos += end + 1
		if fieldType == 'M' || fieldType == 'C' || fieldType == 'D' {
			parts = append(parts, val)
		}
	}
	if len(parts) == 0 {
		return fmt.Errorf("erro PostgreSQL desconhecido")
	}
	return fmt.Errorf("postgres error: %s", strings.Join(parts, " | "))
}

// ============================================================================
// Implementação SCRAM-SHA-256 RFC 5802 / RFC 7677 (Padrão Postgres 14/15/16)
// ============================================================================

type scramSession struct {
	user           string
	pass           string
	clientNonce    string
	clientFirstBare string
}

func newScramSession(user, pass string) *scramSession {
	nonceBytes := make([]byte, 18)
	_, _ = rand.Read(nonceBytes)
	cNonce := base64.StdEncoding.EncodeToString(nonceBytes)
	return &scramSession{
		user:        user,
		pass:        pass,
		clientNonce: cNonce,
	}
}

func (s *scramSession) clientFirstMessage() string {
	s.clientFirstBare = fmt.Sprintf("n=,r=%s", s.clientNonce)
	return "n,," + s.clientFirstBare
}

func (s *scramSession) clientFinalMessage(serverFirst string) (string, error) {
	var rVal, sVal, iVal string
	for _, part := range strings.Split(serverFirst, ",") {
		if strings.HasPrefix(part, "r=") {
			rVal = part[2:]
		} else if strings.HasPrefix(part, "s=") {
			sVal = part[2:]
		} else if strings.HasPrefix(part, "i=") {
			iVal = part[2:]
		}
	}
	if !strings.HasPrefix(rVal, s.clientNonce) {
		return "", fmt.Errorf("SCRAM server nonce inválido")
	}
	salt, err := base64.StdEncoding.DecodeString(sVal)
	if err != nil {
		return "", err
	}
	iters, err := strconv.Atoi(iVal)
	if err != nil || iters <= 0 {
		return "", fmt.Errorf("SCRAM iterations inválido")
	}

	saltedPassword := pbkdf2SHA256([]byte(s.pass), salt, iters)
	clientKey := computeHMAC(saltedPassword, []byte("Client Key"))
	storedKey := sha256.Sum256(clientKey)

	clientFinalWithoutProof := fmt.Sprintf("c=biws,r=%s", rVal)
	authMessage := fmt.Sprintf("%s,%s,%s", s.clientFirstBare, serverFirst, clientFinalWithoutProof)
	clientSignature := computeHMAC(storedKey[:], []byte(authMessage))

	clientProof := make([]byte, len(clientKey))
	for i := range clientKey {
		clientProof[i] = clientKey[i] ^ clientSignature[i]
	}
	proofB64 := base64.StdEncoding.EncodeToString(clientProof)
	return fmt.Sprintf("%s,p=%s", clientFinalWithoutProof, proofB64), nil
}

func computeHMAC(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}

func pbkdf2SHA256(password, salt []byte, iter int) []byte {
	mac := hmac.New(sha256.New, password)
	mac.Write(salt)
	mac.Write([]byte{0, 0, 0, 1})
	u := mac.Sum(nil)
	out := make([]byte, len(u))
	copy(out, u)
	for i := 2; i <= iter; i++ {
		mac.Reset()
		mac.Write(u)
		u = mac.Sum(nil)
		for j := range out {
			out[j] ^= u[j]
		}
	}
	return out
}

