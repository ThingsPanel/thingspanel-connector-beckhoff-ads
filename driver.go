package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var little = binary.LittleEndian

type adsPoint struct {
	Name, Type    string
	Group, Offset uint32
	Width         uint32
}

var fieldName = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]{0,79}$")
var widths = map[string]uint32{"BOOL": 1, "SINT": 1, "USINT": 1, "INT": 2, "UINT": 2, "DINT": 4, "UDINT": 4, "LINT": 8, "ULINT": 8, "REAL": 4, "LREAL": 8}

func Schema() map[string]any {
	return map[string]any{"type": "object", "title": "Beckhoff ADS", "required": []string{"source_id", "host", "target_net_id", "source_net_id", "points"}, "properties": map[string]any{
		"source_id": map[string]any{"type": "string"}, "host": map[string]any{"type": "string"}, "port": map[string]any{"type": "integer", "default": 48898},
		"target_net_id": map[string]any{"type": "string", "title": "Target AMS Net ID"}, "source_net_id": map[string]any{"type": "string", "title": "Configured local AMS Net ID"},
		"target_ams_port": map[string]any{"type": "integer", "default": 851}, "source_ams_port": map[string]any{"type": "integer", "default": 32905},
		"timeout_ms": map[string]any{"type": "integer", "default": 2000},
		"points":     map[string]any{"type": "array", "minItems": 1, "maxItems": 64, "items": map[string]any{"type": "object", "required": []string{"name", "index_group", "index_offset", "type"}, "properties": map[string]any{"name": map[string]any{"type": "string"}, "index_group": map[string]any{"type": "string", "title": "Decimal or 0x hex"}, "index_offset": map[string]any{"type": "string", "title": "Decimal or 0x hex"}, "type": map[string]any{"type": "string", "enum": []string{"BOOL", "SINT", "USINT", "INT", "UINT", "DINT", "UDINT", "LINT", "ULINT", "REAL", "LREAL"}}}}},
	}}
}
func number(v any, fallback uint64, bits int) (uint64, error) {
	if v == nil {
		return fallback, nil
	}
	s := fmt.Sprint(v)
	base := 10
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		s = s[2:]
		base = 16
	}
	return strconv.ParseUint(s, base, bits)
}
func parsePoints(cfg map[string]any) ([]adsPoint, error) {
	if value(cfg, "source_id") == "" {
		return nil, errors.New("source_id required")
	}
	raw, ok := cfg["points"].([]any)
	if !ok || len(raw) == 0 || len(raw) > 64 {
		return nil, errors.New("provide 1..64 points")
	}
	arr := []adsPoint{}
	seen := map[string]bool{}
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, errors.New("point must be object")
		}
		name, typ := value(m, "name"), strings.ToUpper(value(m, "type"))
		w := widths[typ]
		if !fieldName.MatchString(name) || name == "observed_at" || seen[name] || w == 0 {
			return nil, errors.New("invalid point name or type")
		}
		if m["index_group"] == nil || m["index_offset"] == nil {
			return nil, errors.New("index required")
		}
		g, e := number(m["index_group"], 0, 32)
		if e != nil {
			return nil, e
		}
		o, e := number(m["index_offset"], 0, 32)
		if e != nil {
			return nil, e
		}
		seen[name] = true
		arr = append(arr, adsPoint{name, typ, uint32(g), uint32(o), w})
	}
	return arr, nil
}
func address(id string, port uint16) ([8]byte, error) {
	var a [8]byte
	parts := strings.Split(id, ".")
	if len(parts) != 6 {
		return a, errors.New("AMS Net ID needs six components")
	}
	for i, p := range parts {
		n, e := strconv.ParseUint(p, 10, 8)
		if e != nil {
			return a, e
		}
		a[i] = byte(n)
	}
	if port == 0 {
		return a, errors.New("AMS port must be positive")
	}
	little.PutUint16(a[6:], port)
	return a, nil
}

type adsClient struct {
	conn           net.Conn
	source, target [8]byte
	invoke         uint32
	timeout        time.Duration
}

func connect(ctx context.Context, cfg map[string]any) (*adsClient, error) {
	host := value(cfg, "host")
	if host == "" || strings.ContainsAny(host, " /\t\n") {
		return nil, errors.New("invalid host")
	}
	port, e := number(cfg["port"], 48898, 16)
	if e != nil || port == 0 {
		return nil, errors.New("invalid TCP port")
	}
	tp, e := number(cfg["target_ams_port"], 851, 16)
	if e != nil {
		return nil, e
	}
	sp, e := number(cfg["source_ams_port"], 32905, 16)
	if e != nil {
		return nil, e
	}
	target, e := address(value(cfg, "target_net_id"), uint16(tp))
	if e != nil {
		return nil, e
	}
	source, e := address(value(cfg, "source_net_id"), uint16(sp))
	if e != nil {
		return nil, e
	}
	ms, e := number(cfg["timeout_ms"], 2000, 16)
	if e != nil || ms < 100 || ms > 5000 {
		return nil, errors.New("timeout must be 100..5000ms")
	}
	c := &adsClient{source: source, target: target, timeout: time.Duration(ms) * time.Millisecond}
	c.conn, e = (&net.Dialer{Timeout: c.timeout}).DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(int(port))))
	if e != nil {
		return nil, e
	}
	return c, nil
}
func writeAll(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, e := w.Write(b)
		if e != nil {
			return e
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		b = b[n:]
	}
	return nil
}
func (c *adsClient) read(ctx context.Context, p adsPoint) ([]byte, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	deadline := time.Now().Add(c.timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if e := c.conn.SetDeadline(deadline); e != nil {
		return nil, e
	}
	c.invoke++
	req := make([]byte, 50)
	little.PutUint32(req[2:6], 44)
	copy(req[6:14], c.target[:])
	copy(req[14:22], c.source[:])
	little.PutUint16(req[22:24], 2)
	little.PutUint16(req[24:26], 4)
	little.PutUint32(req[26:30], 12)
	little.PutUint32(req[34:38], c.invoke)
	little.PutUint32(req[38:42], p.Group)
	little.PutUint32(req[42:46], p.Offset)
	little.PutUint32(req[46:50], p.Width)
	if e := writeAll(c.conn, req); e != nil {
		return nil, e
	}
	header := make([]byte, 6)
	if _, e := io.ReadFull(c.conn, header); e != nil {
		return nil, e
	}
	n := little.Uint32(header[2:])
	if little.Uint16(header[:2]) != 0 || n < 32 || n > 4096 {
		return nil, errors.New("invalid AMS TCP header")
	}
	b := make([]byte, n)
	if _, e := io.ReadFull(c.conn, b); e != nil {
		return nil, e
	}
	if string(b[:8]) != string(c.source[:]) || string(b[8:16]) != string(c.target[:]) || little.Uint16(b[16:18]) != 2 || little.Uint16(b[18:20]) != 5 || little.Uint32(b[28:32]) != c.invoke {
		return nil, errors.New("mismatched ADS read response")
	}
	if little.Uint32(b[20:24]) != n-32 {
		return nil, errors.New("AMS length mismatch")
	}
	if errcode := little.Uint32(b[24:28]); errcode != 0 {
		return nil, fmt.Errorf("AMS error %d", errcode)
	}
	if n < 40 {
		return nil, errors.New("short ADS read response")
	}
	if result := little.Uint32(b[32:36]); result != 0 {
		return nil, fmt.Errorf("ADS read error 0x%x", result)
	}
	actual := little.Uint32(b[36:40])
	if actual != p.Width || actual != n-40 {
		return nil, errors.New("ADS read width mismatch")
	}
	return b[40:], nil
}
func decode(typ string, b []byte) (any, error) {
	if uint32(len(b)) != widths[typ] || len(b) == 0 {
		return nil, errors.New("invalid typed data")
	}
	switch typ {
	case "BOOL":
		if b[0] > 1 {
			return nil, errors.New("invalid BOOL")
		}
		return b[0] != 0, nil
	case "SINT":
		return int8(b[0]), nil
	case "USINT":
		return b[0], nil
	case "INT":
		return int16(little.Uint16(b)), nil
	case "UINT":
		return little.Uint16(b), nil
	case "DINT":
		return int32(little.Uint32(b)), nil
	case "UDINT":
		return little.Uint32(b), nil
	case "LINT":
		return int64(little.Uint64(b)), nil
	case "ULINT":
		return little.Uint64(b), nil
	case "REAL":
		v := math.Float32frombits(little.Uint32(b))
		if !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0) {
			return v, nil
		}
	case "LREAL":
		v := math.Float64frombits(little.Uint64(b))
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			return v, nil
		}
	}
	return nil, errors.New("unsupported or nonfinite value")
}
func Collect(ctx context.Context, cfg map[string]any) (map[string]map[string]any, error) {
	points, e := parsePoints(cfg)
	if e != nil {
		return nil, e
	}
	c, e := connect(ctx, cfg)
	if e != nil {
		return nil, e
	}
	defer c.conn.Close()
	data := map[string]any{}
	for _, p := range points {
		b, e := c.read(ctx, p)
		if e != nil {
			return nil, fmt.Errorf("read %s: %w", p.Name, e)
		}
		v, e := decode(p.Type, b)
		if e != nil {
			return nil, e
		}
		data[p.Name] = v
	}
	data["observed_at"] = time.Now().UTC().Format(time.RFC3339Nano)
	return map[string]map[string]any{"plc": data}, nil
}
func Discover(ctx context.Context, cfg map[string]any) ([]Device, error) {
	if _, e := Collect(ctx, cfg); e != nil {
		return nil, e
	}
	return []Device{{ID: "plc", Name: value(cfg, "source_id"), Description: "Configured ADS controller and scalar points"}}, nil
}
