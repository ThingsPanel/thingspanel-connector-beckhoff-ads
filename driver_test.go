package main

import (
	"context"
	"io"
	"net"
	"testing"
	"time"
)

func fixture(t *testing.T, malformed bool) (int, func()) {
	t.Helper()
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	go func() {
		for {
			conn, e := l.Accept()
			if e != nil {
				return
			}
			go func() {
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(time.Second * 5))
				for {
					req := make([]byte, 50)
					if _, e := io.ReadFull(conn, req); e != nil {
						return
					}
					// Fixed wire vector: ADS read command 2, request flags 4, data len 12;
					// verify route, invoke, group, offset and width before responding.
					if little.Uint16(req[:2]) != 0 || little.Uint32(req[2:6]) != 44 || little.Uint16(req[22:24]) != 2 || little.Uint16(req[24:26]) != 4 || little.Uint32(req[26:30]) != 12 || little.Uint32(req[38:42]) != 0x4020 || little.Uint32(req[42:46]) != 100 || little.Uint32(req[46:50]) != 4 {
						return
					}
					res := make([]byte, 50)
					little.PutUint32(res[2:6], 44)
					copy(res[6:14], req[14:22])
					copy(res[14:22], req[6:14])
					little.PutUint16(res[22:24], 2)
					little.PutUint16(res[24:26], 5)
					little.PutUint32(res[26:30], 12)
					copy(res[34:38], req[34:38])
					if malformed {
						res[34]++
					}
					little.PutUint32(res[42:46], 4)
					little.PutUint32(res[46:50], 42)
					if _, e = conn.Write(res[:13]); e != nil {
						return
					}
					if _, e = conn.Write(res[13:]); e != nil {
						return
					}
				}
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, func() { l.Close() }
}
func config(port int) map[string]any {
	return map[string]any{"source_id": "fixture", "host": "127.0.0.1", "port": port, "source_net_id": "127.0.0.1.1.1", "target_net_id": "192.168.1.50.1.1", "points": []any{map[string]any{"name": "counter", "index_group": "0x4020", "index_offset": "100", "type": "DINT"}}}
}
func TestADSReadWire(t *testing.T) {
	port, done := fixture(t, false)
	defer done()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	d, e := Discover(ctx, config(port))
	if e != nil || len(d) != 1 {
		t.Fatalf("discover: %v %v", d, e)
	}
	v, e := Collect(ctx, config(port))
	if e != nil || v["plc"]["counter"] != int32(42) {
		t.Fatalf("collect: %v %v", v, e)
	}
}
func TestMalformed(t *testing.T) {
	port, done := fixture(t, true)
	defer done()
	if _, e := Collect(context.Background(), config(port)); e == nil {
		t.Fatal("mismatched invoke must fail")
	}
}
func TestInvalidConfig(t *testing.T) {
	if _, e := Collect(context.Background(), map[string]any{}); e == nil {
		t.Fatal("must reject empty config")
	}
}
