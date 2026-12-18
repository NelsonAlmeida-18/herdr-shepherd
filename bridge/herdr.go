package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"
)

const maxHerdrLine = 4 << 20

type herdrErr struct{ Code, Message string }

func (e *herdrErr) Error() string { return e.Code + ": " + e.Message }

type herdr struct{ sock string }

type envelope struct {
	ID     string          `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *herdrErr       `json:"error"`
}

func (h herdr) dial(method string, params any, deadline time.Duration) (net.Conn, *bufio.Reader, error) {
	c, err := net.DialTimeout("unix", h.sock, 3*time.Second)
	if err != nil {
		return nil, nil, err
	}
	if deadline > 0 {
		c.SetDeadline(time.Now().Add(deadline))
	}
	req, _ := json.Marshal(map[string]any{"id": "bridge", "method": method, "params": params})
	if _, err := c.Write(append(req, '\n')); err != nil {
		c.Close()
		return nil, nil, err
	}
	return c, bufio.NewReaderSize(c, 64<<10), nil
}

func readLine(r *bufio.Reader) ([]byte, error) {
	var out []byte
	for {
		part, isPrefix, err := r.ReadLine()
		if err != nil {
			return nil, err
		}
		out = append(out, part...)
		if len(out) > maxHerdrLine {
			return nil, fmt.Errorf("herdr line exceeds %d bytes", maxHerdrLine)
		}
		if !isPrefix {
			return out, nil
		}
	}
}

func parseEnvelope(line []byte) (json.RawMessage, error) {
	var e envelope
	if err := json.Unmarshal(line, &e); err != nil {
		return nil, err
	}
	if e.Error != nil {
		return nil, e.Error
	}
	return e.Result, nil
}

// read fetches recent terminal text. Full-screen agents (Claude, OpenCode) can only page back through their
// history while idle, so a long `recent` read of a working or blocked agent fails with agent_not_idle; fall back
// to the visible screen, which is what the phone needs to answer a prompt.
func (h herdr) read(method string, params map[string]any) (json.RawMessage, error) {
	res, err := h.call(method, params)
	var he *herdrErr
	if errors.As(err, &he) && he.Code == "agent_not_idle" {
		vis := map[string]any{}
		for k, v := range params {
			vis[k] = v
		}
		vis["source"] = "visible"
		delete(vis, "lines")
		return h.call(method, vis)
	}
	return res, err
}

// call performs one request/response round trip on a fresh connection.
func (h herdr) call(method string, params any) (json.RawMessage, error) {
	return h.callWithin(method, params, 10*time.Second)
}

func (h herdr) callWithin(method string, params any, d time.Duration) (json.RawMessage, error) {
	c, r, err := h.dial(method, params, d)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	line, err := readLine(r)
	if err != nil {
		return nil, err
	}
	return parseEnvelope(line)
}
