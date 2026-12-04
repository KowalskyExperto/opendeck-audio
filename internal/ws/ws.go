package ws

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

const (
	opContinuation = 0x0
	opText         = 0x1
	opBinary       = 0x2
	opClose        = 0x8
	opPing         = 0x9
	opPong         = 0xA
)

// Conn represents a minimal RFC 6455 WebSocket connection.
type Conn struct {
	netConn  net.Conn
	br       *bufio.Reader
	isClient bool
	writeMu  sync.Mutex
	closeMu  sync.Mutex
	closed   bool
}

// Dial connects to a ws:// URL and completes the HTTP/1.1 WebSocket upgrade handshake.
func Dial(rawURL string, timeout time.Duration) (*Conn, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse websocket url: %w", err)
	}
	if u.Scheme != "ws" {
		return nil, fmt.Errorf("unsupported websocket scheme %q", u.Scheme)
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		host += ":80"
	}
	path := u.RequestURI()
	if path == "" {
		path = "/"
	}

	netConn, err := net.DialTimeout("tcp", host, timeout)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", host, err)
	}

	keyBytes := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, keyBytes); err != nil {
		netConn.Close()
		return nil, fmt.Errorf("generate websocket key: %w", err)
	}
	secKey := base64.StdEncoding.EncodeToString(keyBytes)

	req := fmt.Sprintf(
		"GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n",
		path, u.Host, secKey,
	)
	if _, err := netConn.Write([]byte(req)); err != nil {
		netConn.Close()
		return nil, fmt.Errorf("write handshake: %w", err)
	}

	br := bufio.NewReader(netConn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		netConn.Close()
		return nil, fmt.Errorf("read handshake response: %w", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusSwitchingProtocols {
		netConn.Close()
		return nil, fmt.Errorf("unexpected handshake status: %s", resp.Status)
	}

	expectedAccept := computeAccept(secKey)
	if resp.Header.Get("Sec-WebSocket-Accept") != expectedAccept {
		netConn.Close()
		return nil, errors.New("invalid Sec-WebSocket-Accept header")
	}

	return &Conn{
		netConn:  netConn,
		br:       br,
		isClient: true,
	}, nil
}

// UpgradeServer performs a server-side RFC 6455 handshake on an accepted net.Conn (used for testing).
func UpgradeServer(netConn net.Conn) (*Conn, error) {
	br := bufio.NewReader(netConn)
	req, err := http.ReadRequest(br)
	if err != nil {
		return nil, fmt.Errorf("read upgrade request: %w", err)
	}
	secKey := req.Header.Get("Sec-WebSocket-Key")
	if secKey == "" {
		return nil, errors.New("missing Sec-WebSocket-Key")
	}
	accept := computeAccept(secKey)
	resp := fmt.Sprintf(
		"HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n",
		accept,
	)
	if _, err := netConn.Write([]byte(resp)); err != nil {
		return nil, fmt.Errorf("write upgrade response: %w", err)
	}
	return &Conn{
		netConn:  netConn,
		br:       br,
		isClient: false,
	}, nil
}

func computeAccept(secKey string) string {
	h := sha1.New()
	h.Write([]byte(secKey + wsGUID))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

// WriteText sends a single UTF-8 text frame. Thread-safe.
func (c *Conn) WriteText(payload []byte) error {
	return c.writeFrame(opText, payload)
}

func (c *Conn) writeFrame(opcode byte, payload []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	var header []byte
	header = append(header, 0x80|opcode) // FIN=1

	maskBit := byte(0)
	if c.isClient {
		maskBit = 0x80
	}

	length := len(payload)
	switch {
	case length <= 125:
		header = append(header, maskBit|byte(length))
	case length <= 65535:
		header = append(header, maskBit|126, byte(length>>8), byte(length))
	default:
		header = append(header, maskBit|127)
		var lenBuf [8]byte
		binary.BigEndian.PutUint64(lenBuf[:], uint64(length))
		header = append(header, lenBuf[:]...)
	}

	if c.isClient {
		var maskKey [4]byte
		if _, err := io.ReadFull(rand.Reader, maskKey[:]); err != nil {
			return err
		}
		header = append(header, maskKey[:]...)
		masked := make([]byte, length)
		for i := range payload {
			masked[i] = payload[i] ^ maskKey[i%4]
		}
		buf := make([]byte, 0, len(header)+len(masked))
		buf = append(buf, header...)
		buf = append(buf, masked...)
		_, err := c.netConn.Write(buf)
		return err
	}

	buf := make([]byte, 0, len(header)+len(payload))
	buf = append(buf, header...)
	buf = append(buf, payload...)
	_, err := c.netConn.Write(buf)
	return err
}

// ReadText reads the next complete text message, automatically replying to Ping frames.
func (c *Conn) ReadText() ([]byte, error) {
	var message []byte
	inFragment := false

	for {
		fin, opcode, payload, err := c.readFrame()
		if err != nil {
			return nil, err
		}

		switch opcode {
		case opPing:
			_ = c.writeFrame(opPong, payload)
			continue
		case opPong:
			continue
		case opClose:
			_ = c.writeFrame(opClose, nil)
			return nil, io.EOF
		case opText, opBinary:
			if inFragment {
				return nil, errors.New("unexpected data frame during fragmented message")
			}
			message = append(message[:0], payload...)
			if fin {
				return message, nil
			}
			inFragment = true
		case opContinuation:
			if !inFragment {
				return nil, errors.New("unexpected continuation frame")
			}
			message = append(message, payload...)
			if fin {
				return message, nil
			}
		default:
			return nil, fmt.Errorf("unsupported websocket opcode 0x%x", opcode)
		}
	}
}

func (c *Conn) readFrame() (fin bool, opcode byte, payload []byte, err error) {
	var head [2]byte
	if _, err = io.ReadFull(c.br, head[:]); err != nil {
		return false, 0, nil, err
	}

	fin = (head[0] & 0x80) != 0
	opcode = head[0] & 0x0F
	masked := (head[1] & 0x80) != 0
	length := uint64(head[1] & 0x7F)

	switch length {
	case 126:
		var ext [2]byte
		if _, err = io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err = io.ReadFull(c.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}

	// Guard against runaway allocations on corrupt frames (16 MiB cap).
	if length > 16*1024*1024 {
		return false, 0, nil, fmt.Errorf("frame payload too large: %d", length)
	}

	var maskKey [4]byte
	if masked {
		if _, err = io.ReadFull(c.br, maskKey[:]); err != nil {
			return false, 0, nil, err
		}
	}

	payload = make([]byte, length)
	if length > 0 {
		if _, err = io.ReadFull(c.br, payload); err != nil {
			return false, 0, nil, err
		}
	}

	if masked {
		for i := range payload {
			payload[i] ^= maskKey[i%4]
		}
	}

	return fin, opcode, payload, nil
}

// Close gracefully closes the WebSocket connection.
func (c *Conn) Close() error {
	c.closeMu.Lock()
	if c.closed {
		c.closeMu.Unlock()
		return nil
	}
	c.closed = true
	c.closeMu.Unlock()

	_ = c.writeFrame(opClose, nil)
	return c.netConn.Close()
}
