// Package pop3 is a small POP3 client (RFC 1939, STLS of RFC 2595). It trusts
// nothing the server says: every command has a deadline, and lines, lists and
// the bytes of a session are bounded.
package pop3

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	commandTimeout = time.Minute
	sessionBytes   = 256 << 20
	maxLine        = 4096 // of a reply or a list, not of a message
	maxUID         = 70   // RFC 1939
)

var (
	// ErrInUse is a mailbox that another session has locked.
	ErrInUse = errors.New("the mailbox is in use")
	// ErrRefused is a command the server refused; the session goes on. Any
	// other error of a Conn ends it.
	ErrRefused = errors.New("refused by the server")
)

// Server is a mailbox to sign in to.
type Server struct {
	addr, host, user, pass string
	implicitTLS, plain     bool

	TLS     *tls.Config   // nil verifies the server's name; for tests
	Timeout time.Duration // of one command, 0 is a minute
	Bytes   int64         // of one session, 0 is 256 MiB
}

// Parse reads pop3s://user@host:port (TLS) or pop3://user@host:port (STLS
// required, ?tls=none allows plain text). The password comes from the argument
// or the URL and may be missing: see HasPassword. Errors hold nothing of either.
func Parse(rawURL, password string) (*Server, error) {
	bad := errors.New("invalid POP3 URL")
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" || u.User == nil || u.User.Username() == "" {
		return nil, bad
	}
	s := &Server{host: u.Hostname(), user: u.User.Username(), pass: password}
	port := u.Port()
	switch u.Scheme {
	case "pop3":
		s.plain = u.Query().Get("tls") == "none"
		if port == "" {
			port = "110"
		}
	case "pop3s":
		s.implicitTLS = true
		if port == "" {
			port = "995"
		}
	default:
		return nil, bad
	}
	if s.pass == "" {
		s.pass, _ = u.User.Password()
	}
	if strings.ContainsAny(s.user+s.pass, "\r\n\x00") {
		return nil, bad
	}
	s.addr = net.JoinHostPort(s.host, port)
	return s, nil
}

// HasPassword reports whether there is a password to sign in with.
func (s *Server) HasPassword() bool { return s.pass != "" }

// Conn is one session. Deletions take effect with Quit only.
type Conn struct {
	conn    net.Conn
	r       *bufio.Reader
	limit   *io.LimitedReader
	timeout time.Duration
	stop    func() bool
	noTop   bool
	broken  bool
}

// Dial connects and signs in. The password isn't sent in plain text unless
// the URL allows it. Errors are categories without the server's text.
func (s *Server) Dial(ctx context.Context) (*Conn, error) {
	timeout, limit := s.Timeout, s.Bytes
	if timeout <= 0 {
		timeout = commandTimeout
	}
	if limit <= 0 {
		limit = sessionBytes
	}
	dialer := &net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "tcp", s.addr)
	if err != nil {
		return nil, errors.New("cannot connect")
	}
	c := &Conn{timeout: timeout, limit: &io.LimitedReader{N: limit}}
	raw := conn
	c.stop = context.AfterFunc(ctx, func() { raw.Close() })
	c.use(conn)
	if s.implicitTLS {
		if err = c.secure(ctx, s.tls()); err != nil {
			c.Close()
			return nil, err
		}
	}
	if err = c.signIn(ctx, s); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func (s *Server) tls() *tls.Config {
	if s.TLS != nil {
		return s.TLS
	}
	return &tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}
}

func (c *Conn) signIn(ctx context.Context, s *Server) error {
	c.deadline()
	if _, err := c.reply(); err != nil {
		return fmt.Errorf("greeting: %w", err)
	}
	if !s.implicitTLS && !s.plain {
		if _, err := c.command("STLS"); err != nil {
			return fmt.Errorf("STLS: %w", err)
		}
		// Whatever came before the handshake isn't protected by it.
		if c.r.Buffered() > 0 {
			return errors.New("STLS: data before the handshake")
		}
		if err := c.secure(ctx, s.tls()); err != nil {
			return err
		}
	}
	if _, err := c.command("USER " + s.user); err != nil {
		return fmt.Errorf("sign-in: %w", err)
	}
	if _, err := c.command("PASS " + s.pass); err != nil {
		return fmt.Errorf("sign-in: %w", err)
	}
	return nil
}

func (c *Conn) use(conn net.Conn) {
	c.conn, c.limit.R = conn, conn
	c.r = bufio.NewReaderSize(c.limit, maxLine)
}

func (c *Conn) secure(ctx context.Context, cfg *tls.Config) error {
	c.deadline()
	t := tls.Client(c.conn, cfg)
	if err := t.HandshakeContext(ctx); err != nil {
		return errors.New("TLS handshake failed")
	}
	c.use(t)
	return nil
}

func (c *Conn) deadline() { _ = c.conn.SetDeadline(time.Now().Add(c.timeout)) }

// fail ends the session: what follows on the connection can't be trusted.
func (c *Conn) fail(category string) error {
	c.broken = true
	return errors.New(category)
}

// Broken reports whether the session has ended.
func (c *Conn) Broken() bool { return c.broken }

// command sends one line and reads the first line of the reply.
func (c *Conn) command(line string) (string, error) {
	if c.broken {
		return "", errors.New("the session has ended")
	}
	// An answer to nothing would be taken for the answer to this command.
	if c.r.Buffered() > 0 {
		return "", c.fail("data without a command")
	}
	c.deadline()
	if _, err := io.WriteString(c.conn, line+"\r\n"); err != nil {
		return "", c.fail("connection lost")
	}
	return c.reply()
}

func (c *Conn) reply() (string, error) {
	line, err := c.line()
	if err != nil {
		return "", err
	}
	status, text, _ := strings.Cut(line, " ")
	switch status {
	case "+OK":
		return text, nil
	case "-ERR":
		if strings.HasPrefix(strings.ToUpper(text), "[IN-USE]") {
			return "", ErrInUse
		}
		return "", ErrRefused
	}
	return "", c.fail("not a POP3 reply")
}

// line reads one bounded line without its end.
func (c *Conn) line() (string, error) {
	b, err := c.r.ReadSlice('\n')
	switch {
	case err == bufio.ErrBufferFull:
		return "", c.fail("a line is too long")
	case err != nil:
		return "", c.fail("connection lost or timed out")
	case !bytes.HasSuffix(b, []byte("\r\n")):
		return "", c.fail("a line doesn't end with CRLF")
	}
	return string(b[:len(b)-2]), nil
}

// Count is the number of messages (STAT).
func (c *Conn) Count() (int, error) {
	text, err := c.command("STAT")
	if err != nil {
		return 0, err
	}
	first, _, _ := strings.Cut(text, " ")
	n, err := strconv.Atoi(first)
	if err != nil || n < 0 {
		return 0, c.fail("not a STAT reply")
	}
	return n, nil
}

// Message is one message of the session. Its UID stays the same in later ones.
type Message struct {
	Number int
	UID    string
}

// List gives the messages, oldest first (UIDL). count is what Count said; a
// list that differs from it is an error, and so is a UID given twice: it must
// name one message (RFC 1939), or a deletion could hit the wrong one.
func (c *Conn) List(count int) ([]Message, error) {
	if _, err := c.command("UIDL"); err != nil {
		return nil, err
	}
	var out []Message
	seen := map[string]bool{}
	for {
		line, err := c.line()
		if err != nil {
			return nil, err
		}
		if line == "." {
			break
		}
		number, uid, _ := strings.Cut(line, " ")
		n, err := strconv.Atoi(number)
		if err != nil || n != len(out)+1 || n > count || !validUID(uid) || seen[uid] {
			return nil, c.fail("not a list of the messages")
		}
		seen[uid] = true
		out = append(out, Message{n, uid})
	}
	if len(out) != count {
		return nil, c.fail("not a list of the messages")
	}
	return out, nil
}

func validUID(uid string) bool {
	return uid != "" && len(uid) <= maxUID && !strings.ContainsFunc(uid, func(r rune) bool { return r < '!' || r > '~' })
}

// HasTop reports whether the server still seems to know TOP.
func (c *Conn) HasTop() bool { return !c.noTop }

// Top reads the header and the first lines of the body of message n, cut at
// max octets. A refusal is taken for a server without TOP.
func (c *Conn) Top(n, lines, max int) ([]byte, error) {
	text, err := c.message(fmt.Sprintf("TOP %d %d", n, lines), max)
	if errors.Is(err, ErrRefused) {
		c.noTop = true
	}
	return text, err
}

// Retrieve reads message n, cut at max octets.
func (c *Conn) Retrieve(n, max int) ([]byte, error) {
	return c.message(fmt.Sprintf("RETR %d", n), max)
}

// Left is how many bytes the session may still read.
func (c *Conn) Left() int64 { return c.limit.N }

// message reads a reply that ends with a line of one dot. The rest beyond max
// is read as well and dropped, within the limit of the session. Only CRLF ends
// a line: a server may pass on a message with a bare LF and a dot, which must
// not end it, or its text would answer the next commands.
func (c *Conn) message(command string, max int) ([]byte, error) {
	if _, err := c.command(command); err != nil {
		return nil, err
	}
	var out []byte
	var last byte // of the piece before
	for start := true; ; {
		// A long line comes in pieces.
		b, err := c.r.ReadSlice('\n')
		if err != nil && err != bufio.ErrBufferFull {
			return nil, c.fail("connection lost or timed out")
		}
		if start && string(b) == ".\r\n" {
			return out, nil
		}
		ended := bytes.HasSuffix(b, []byte("\r\n")) || last == '\r' && string(b) == "\n"
		last = b[len(b)-1]
		if start && b[0] == '.' {
			b = b[1:]
		}
		out = append(out, b[:min(len(b), max-len(out))]...)
		start = ended
	}
}

// Delete marks message n for deletion.
func (c *Conn) Delete(n int) error {
	_, err := c.command(fmt.Sprintf("DELE %d", n))
	return err
}

// Quit ends the session and deletes the marked messages.
func (c *Conn) Quit() error {
	_, err := c.command("QUIT")
	c.Close()
	if err != nil {
		return fmt.Errorf("QUIT: %w", err)
	}
	return nil
}

// Close ends the session without deleting anything.
func (c *Conn) Close() {
	c.stop()
	c.broken = true
	_ = c.conn.Close()
}
