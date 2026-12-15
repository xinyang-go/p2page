package server

import (
	"context"
	"encoding/json"
	"errors"

	"p2page/internal/protocol"
	"p2page/internal/store"
)

const settingDefaultICE = "default_ice_servers"

func (s *Server) builtinICEServers() []protocol.IceServer {
	if len(s.cfg.BuiltinICE) > 0 {
		return protocol.CloneICEServers(s.cfg.BuiltinICE)
	}
	return protocol.DefaultICEServers()
}

// defaultICEServers returns the effective global ICE configuration: the
// administrator setting if non-empty, otherwise the built-in defaults.
func (s *Server) defaultICEServers(ctx context.Context) []protocol.IceServer {
	raw, err := s.store.GetSetting(ctx, settingDefaultICE)
	if err == nil && raw != "" {
		var list []protocol.IceServer
		if json.Unmarshal([]byte(raw), &list) == nil && len(list) > 0 {
			if normalized, err := protocol.NormalizeICEServers(list); err == nil && len(normalized) > 0 {
				return normalized
			}
		}
	}
	if errors.Is(err, store.ErrNotFound) || err == nil {
		return s.builtinICEServers()
	}
	return s.builtinICEServers()
}

func (s *Server) effectiveAppICE(ctx context.Context, app *store.App) []protocol.IceServer {
	var custom []protocol.IceServer
	if app.ICEServersJSON != "" {
		_ = json.Unmarshal([]byte(app.ICEServersJSON), &custom)
	}
	if len(custom) > 0 {
		if normalized, err := protocol.NormalizeICEServers(custom); err == nil && len(normalized) > 0 {
			return normalized
		}
	}
	return s.defaultICEServers(ctx)
}
