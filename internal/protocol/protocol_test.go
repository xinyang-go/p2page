package protocol

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"testing"
)

func TestFrameRoundTrip(t *testing.T) {
	frame := EncodeFrame(TypeRespData, 0x01020304, []byte("hello"))
	typ, id, payload, err := DecodeFrame(frame)
	if err != nil {
		t.Fatal(err)
	}
	if typ != TypeRespData || id != 0x01020304 || !bytes.Equal(payload, []byte("hello")) {
		t.Fatalf("unexpected decode: type=%d id=%x payload=%q", typ, id, payload)
	}
	if _, _, _, err := DecodeFrame([]byte{1, 2}); err == nil {
		t.Fatal("expected short frame error")
	}
}

func TestWindowFrame(t *testing.T) {
	frame := EncodeWindowFrame(TypeRespWindow, 7, 123456)
	typ, id, payload, err := DecodeFrame(frame)
	if err != nil || typ != TypeRespWindow || id != 7 {
		t.Fatalf("unexpected frame: %v %d %d", err, typ, id)
	}
	n, err := DecodeWindowPayload(payload)
	if err != nil || n != 123456 {
		t.Fatalf("unexpected window: %d %v", n, err)
	}
	if _, err := DecodeWindowPayload([]byte{1, 2, 3}); err == nil {
		t.Fatal("expected invalid window error")
	}
}

func TestWSCloseRoundTrip(t *testing.T) {
	frame := EncodeWSClose(9, 1000, "bye")
	typ, id, payload, err := DecodeFrame(frame)
	if err != nil || typ != TypeWSClose || id != 9 {
		t.Fatalf("bad frame: %v %d %d", err, typ, id)
	}
	code, reason, err := DecodeWSClose(payload)
	if err != nil || code != 1000 || reason != "bye" {
		t.Fatalf("bad close: %d %q %v", code, reason, err)
	}
	if _, _, err := DecodeWSClose([]byte{1}); err == nil {
		t.Fatal("expected close decode error")
	}
	// Long reason is truncated to 123 bytes and remains valid UTF-8.
	long := make([]byte, 200)
	for i := range long {
		long[i] = 'a'
	}
	_, id, payload, _ = DecodeFrame(EncodeWSClose(1, 1001, string(long)))
	if binary.BigEndian.Uint16(payload[:2]) != 1001 || len(payload[2:]) != 123 {
		t.Fatalf("unexpected truncation: %d", len(payload[2:]))
	}
}

func TestJSONFrameLimit(t *testing.T) {
	if _, err := EncodeJSONFrame(TypeOpen, 1, OpenRequest{URL: string(make([]byte, MaxMetadataSize+10))}); err == nil {
		t.Fatal("expected oversized metadata to fail")
	}
}

func TestNormalizeICEServers(t *testing.T) {
	list, err := NormalizeICEServers([]IceServer{
		{URLs: []string{" stun:stun.example.com:3478 ", "stun:stun.example.com:3478"}, Username: "ignored", Credential: "ignored"},
		{URLs: []string{"turn:turn.example.com:3478?transport=udp"}, Username: " u ", Credential: " p "},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || len(list[0].URLs) != 1 || list[0].URLs[0] != "stun:stun.example.com:3478" {
		t.Fatalf("unexpected stun normalization: %+v", list)
	}
	if list[0].Username != "" || list[0].Credential != "" {
		t.Fatalf("stun creds should be dropped: %+v", list[0])
	}
	if list[1].Username != "u" || list[1].Credential != "p" {
		t.Fatalf("turn creds missing: %+v", list[1])
	}
	if empty, err := NormalizeICEServers(nil); err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("nil input should normalize to empty slice, got %#v %v", empty, err)
	}
	invalid := [][]IceServer{
		{{URLs: []string{"http://example.com"}}},
		{{URLs: []string{"turn:turn.example.com:3478"}}},
		{{URLs: []string{}}},
		{{URLs: []string{"turn:turn.example.com:3478"}, Username: "u"}},
		{{URLs: []string{"stun:a b"}}},
	}
	for i, in := range invalid {
		if _, err := NormalizeICEServers(in); err == nil {
			t.Fatalf("case %d should fail", i)
		}
	}
	// Marshalling must match the browser/pion field names.
	b, _ := json.Marshal(list[1])
	if !bytes.Contains(b, []byte(`"urls"`)) || !bytes.Contains(b, []byte(`"credential"`)) {
		t.Fatalf("unexpected json: %s", b)
	}
}
