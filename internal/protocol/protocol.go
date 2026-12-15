// Package protocol defines the binary framing protocol spoken over the
// WebRTC data channel between the browser bridge and the p2page client, as
// well as the shared ICE server configuration format.
package protocol

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"
)

// Frame types. Every frame has the layout:
//
//	[1 byte type][4 bytes big-endian stream id][payload...]
//
// Keeping the stream id in every frame makes the JavaScript decoder trivial
// and leaves room for multiplexing HTTP requests, WebSockets and control
// messages on a single reliable ordered SCTP data channel.
const (
	TypeOpen        byte = 1
	TypeReqData     byte = 2
	TypeReqEnd      byte = 3
	TypeReqAbort    byte = 4
	TypeRespHead    byte = 5
	TypeRespData    byte = 6
	TypeRespEnd     byte = 7
	TypeRespAbort   byte = 8
	TypeReqWindow   byte = 9
	TypeRespWindow  byte = 10
	TypePing        byte = 11
	TypePong        byte = 12
	TypeCancel      byte = 13
	TypeWSOpen      byte = 20
	TypeWSOpened    byte = 21
	TypeWSDataText  byte = 22
	TypeWSDataBin   byte = 23
	TypeWSClose     byte = 24
	TypeWSError     byte = 25
	FrameHeaderSize      = 5
)

// Flow-control defaults (in bytes). Windows are granted per stream so a slow
// download can never starve interactive requests or exhaust browser memory.
const (
	DefaultRequestWindow  = 1024 * 1024
	DefaultResponseWindow = 2 * 1024 * 1024
	ChunkSize             = 48 * 1024
	WSChunkSize           = 32 * 1024
)

// WebSocket data frames carry [flags byte][message bytes]. Bit 0 (WSFlagMore)
// means more frames of the same WebSocket message follow.
const WSFlagMore byte = 1

// MaxMetadataSize caps JSON metadata frames and avoids pathological
// allocations from a misbehaving peer.
const MaxMetadataSize = 60 * 1024

// HeaderPair preserves duplicate headers (notably Set-Cookie) across JSON.
type HeaderPair [2]string

// OpenRequest is the JSON payload of a TypeOpen frame.
type OpenRequest struct {
	Method        string       `json:"method"`
	URL           string       `json:"url"`
	Headers       []HeaderPair `json:"headers"`
	HasBody       bool         `json:"has_body"`
	ContentLength int64        `json:"content_length"`
	PublicOrigin  string       `json:"public_origin"`
}

// ResponseHead is the JSON payload of a TypeRespHead frame.
type ResponseHead struct {
	Status     int          `json:"status"`
	StatusText string       `json:"status_text"`
	Headers    []HeaderPair `json:"headers"`
}

// WSOpenRequest is the JSON payload of a TypeWSOpen frame.
type WSOpenRequest struct {
	Path         string       `json:"path"`
	Protocols    []string     `json:"protocols"`
	Headers      []HeaderPair `json:"headers"`
	PublicOrigin string       `json:"public_origin"`
}

// WSOpened is the JSON payload of a TypeWSOpened frame.
type WSOpened struct {
	Protocol string `json:"protocol"`
}

// EncodeFrame builds a single data-channel message.
func EncodeFrame(typ byte, id uint32, payload []byte) []byte {
	buf := make([]byte, FrameHeaderSize+len(payload))
	buf[0] = typ
	binary.BigEndian.PutUint32(buf[1:5], id)
	copy(buf[5:], payload)
	return buf
}

// DecodeFrame parses a data-channel message.
func DecodeFrame(data []byte) (typ byte, id uint32, payload []byte, err error) {
	if len(data) < FrameHeaderSize {
		return 0, 0, nil, errors.New("frame too short")
	}
	typ = data[0]
	id = binary.BigEndian.Uint32(data[1:5])
	return typ, id, data[FrameHeaderSize:], nil
}

// EncodeJSONFrame marshals v into a frame payload.
func EncodeJSONFrame(typ byte, id uint32, v any) ([]byte, error) {
	payload, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(payload) > MaxMetadataSize {
		return nil, fmt.Errorf("metadata frame too large (%d bytes)", len(payload))
	}
	return EncodeFrame(typ, id, payload), nil
}

// EncodeWindowFrame encodes a uint32 byte-credit update.
func EncodeWindowFrame(typ byte, id uint32, bytes uint32) []byte {
	var payload [4]byte
	binary.BigEndian.PutUint32(payload[:], bytes)
	return EncodeFrame(typ, id, payload[:])
}

// DecodeWindowPayload parses a window frame payload.
func DecodeWindowPayload(payload []byte) (uint32, error) {
	if len(payload) != 4 {
		return 0, errors.New("invalid window frame")
	}
	return binary.BigEndian.Uint32(payload), nil
}

// EncodeWSClose encodes a WebSocket close frame payload containing a 16-bit
// close code followed by an optional UTF-8 reason.
func EncodeWSClose(id uint32, code uint16, reason string) []byte {
	reason = truncateUTF8(reason, 123)
	payload := make([]byte, 2+len(reason))
	binary.BigEndian.PutUint16(payload[:2], code)
	copy(payload[2:], reason)
	return EncodeFrame(TypeWSClose, id, payload)
}

// DecodeWSClose parses a TypeWSClose frame payload.
func DecodeWSClose(payload []byte) (code uint16, reason string, err error) {
	if len(payload) < 2 {
		return 0, "", errors.New("invalid close frame")
	}
	code = binary.BigEndian.Uint16(payload[:2])
	return code, string(payload[2:]), nil
}

func truncateUTF8(s string, max int) string {
	if len(s) <= max {
		return s
	}
	s = s[:max]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// IceServer mirrors the RTCIceServer dictionary in the browser and
// webrtc.ICEServer in pion, limited to static username/password credentials.
type IceServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// DefaultICEServers returns a conservative default usable by both browser and
// client when neither the app nor the administrator configured ICE servers.
func DefaultICEServers() []IceServer {
	return []IceServer{
		{URLs: []string{"stun:stun.cloudflare.com:3478", "stun:stun.l.google.com:19302"}},
	}
}

// CloneICEServers returns a deep copy.
func CloneICEServers(in []IceServer) []IceServer {
	if len(in) == 0 {
		return nil
	}
	out := make([]IceServer, len(in))
	for i, s := range in {
		out[i] = IceServer{Username: s.Username, Credential: s.Credential}
		out[i].URLs = append([]string(nil), s.URLs...)
	}
	return out
}

// NormalizeICEServers trims whitespace, drops empty URL entries and validates
// the whole configuration. It never returns nil for valid input.
func NormalizeICEServers(in []IceServer) ([]IceServer, error) {
	if len(in) == 0 {
		return []IceServer{}, nil
	}
	if len(in) > 16 {
		return nil, errors.New("最多配置 16 个 ICE 服务器")
	}
	out := make([]IceServer, 0, len(in))
	for i, s := range in {
		entry := IceServer{
			Username:   strings.TrimSpace(s.Username),
			Credential: strings.TrimSpace(s.Credential),
		}
		if len(entry.Username) > 256 || len(entry.Credential) > 512 {
			return nil, fmt.Errorf("第 %d 个 ICE 服务器的用户名或凭据过长", i+1)
		}
		if len(s.URLs) == 0 || len(s.URLs) > 8 {
			return nil, fmt.Errorf("第 %d 个 ICE 服务器需要 1-8 个地址", i+1)
		}
		seen := make(map[string]bool, len(s.URLs))
		needsCreds := false
		isTurn := false
		for _, raw := range s.URLs {
			u := strings.TrimSpace(raw)
			if u == "" || len(u) > 512 {
				return nil, fmt.Errorf("第 %d 个 ICE 服务器包含无效地址", i+1)
			}
			lower := strings.ToLower(u)
			switch {
			case strings.HasPrefix(lower, "stun:"), strings.HasPrefix(lower, "stuns:"):
				if len(u) <= len("stun:") {
					return nil, fmt.Errorf("第 %d 个 ICE 服务器地址无效: %s", i+1, u)
				}
			case strings.HasPrefix(lower, "turn:"), strings.HasPrefix(lower, "turns:"):
				if len(u) <= len("turn:") {
					return nil, fmt.Errorf("第 %d 个 ICE 服务器地址无效: %s", i+1, u)
				}
				needsCreds = true
				isTurn = true
			default:
				return nil, fmt.Errorf("第 %d 个 ICE 服务器地址必须以 stun:、stuns:、turn: 或 turns: 开头", i+1)
			}
			if strings.ContainsAny(u, " \t\r\n") {
				return nil, fmt.Errorf("第 %d 个 ICE 服务器地址不能包含空白字符", i+1)
			}
			if pu, err := url.Parse(u); err != nil {
				return nil, fmt.Errorf("第 %d 个 ICE 服务器地址无效: %s", i+1, u)
			} else if isTurn && pu.Host == "" && pu.Opaque == "" {
				return nil, fmt.Errorf("第 %d 个 ICE 服务器地址无效: %s", i+1, u)
			}
			if !seen[u] {
				seen[u] = true
				entry.URLs = append(entry.URLs, u)
			}
		}
		if needsCreds && (entry.Username == "" || entry.Credential == "") {
			return nil, fmt.Errorf("第 %d 个 ICE 服务器是 TURN，必须填写用户名和凭据", i+1)
		}
		if !isTurn {
			// Credentials on a STUN-only entry are meaningless; drop them.
			entry.Username = ""
			entry.Credential = ""
		}
		out = append(out, entry)
	}
	return out, nil
}
