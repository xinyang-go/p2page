package server

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"p2page/internal/auth"
	"p2page/internal/store"
)

type clientDTOType struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	TokenHint   string `json:"token_hint"`
	Enabled     bool   `json:"enabled"`
	Online      bool   `json:"online"`
	CreatedAt   string `json:"created_at"`
	LastSeenAt  any    `json:"last_seen_at"`
	LastIP      string `json:"last_ip"`
	AppCount    int    `json:"app_count"`
	ConnectedAt any    `json:"connected_at"`
}

func validateHumanName(value, field string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", errors.New(field + "不能为空")
	}
	if utf8.RuneCountInString(value) > 64 {
		return "", errors.New(field + "不能超过 64 个字符")
	}
	if strings.ContainsAny(value, "\x00\r\n\t") {
		return "", errors.New(field + "不能包含控制字符")
	}
	return value, nil
}

func (s *Server) clientDTO(c *store.Client, appCount int) clientDTOType {
	dto := clientDTOType{
		ID:         c.ID,
		Name:       c.Name,
		TokenHint:  c.TokenHint,
		Enabled:    c.Enabled,
		Online:     false,
		CreatedAt:  formatUnix(c.CreatedAt),
		LastSeenAt: formatUnixPtr(c.LastSeenAt),
		LastIP:     c.LastIP,
		AppCount:   appCount,
	}
	if c.Enabled {
		if pres, ok := s.hub.getPresence(c.ID); ok {
			dto.Online = true
			dto.ConnectedAt = pres.ConnectedAt.UTC().Format(time.RFC3339)
		}
	}
	return dto
}

func parsePathID(r *http.Request) (int64, error) {
	return auth.ParseUintID(r.PathValue("id"))
}

func (s *Server) handleListClients(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	clients, err := s.store.ListClientsByUser(r.Context(), u.ID)
	if err != nil {
		s.log.Error("list clients failed", "error", err)
		apiError(w, http.StatusInternalServerError, "无法加载客户端列表")
		return
	}
	apps, _ := s.store.ListAppsByUser(r.Context(), u.ID)
	counts := make(map[int64]int)
	for _, a := range apps {
		counts[a.ClientID]++
	}
	out := make([]clientDTOType, 0, len(clients))
	for i := range clients {
		out = append(out, s.clientDTO(&clients[i], counts[clients[i].ID]))
	}
	apiJSON(w, http.StatusOK, map[string]any{"clients": out})
}

func (s *Server) handleCreateClient(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	name, err := validateHumanName(req.Name, "客户端名称")
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := currentUser(r)
	existing, err := s.store.ListClientsByUser(r.Context(), u.ID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "服务器内部错误")
		return
	}
	if len(existing) >= 100 {
		apiError(w, http.StatusBadRequest, "每个账号最多添加 100 个客户端")
		return
	}
	token, err := auth.NewClientToken()
	if err != nil {
		s.log.Error("generate client token failed", "error", err)
		apiError(w, http.StatusInternalServerError, "生成 Token 失败")
		return
	}
	now := time.Now().Unix()
	client, err := s.store.CreateClient(r.Context(), u.ID, name, auth.HashToken(token), auth.TokenHint(token), now)
	if err != nil {
		s.log.Error("create client failed", "error", err)
		apiError(w, http.StatusInternalServerError, "创建客户端失败")
		return
	}
	apiJSON(w, http.StatusCreated, map[string]any{
		"client": s.clientDTO(client, 0),
		"token":  token,
	})
}

func (s *Server) handleUpdateClient(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		Name    *string `json:"name"`
		Enabled *bool   `json:"enabled"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Name == nil && req.Enabled == nil {
		apiError(w, http.StatusBadRequest, "没有需要更新的内容")
		return
	}
	u := currentUser(r)
	client, err := s.store.GetClient(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && client.UserID != u.ID) {
		apiError(w, http.StatusNotFound, "客户端不存在")
		return
	}
	if err != nil {
		apiError(w, http.StatusInternalServerError, "服务器内部错误")
		return
	}
	if req.Name != nil {
		name, err := validateHumanName(*req.Name, "客户端名称")
		if err != nil {
			apiError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := s.store.UpdateClientName(r.Context(), id, u.ID, name); err != nil {
			apiError(w, http.StatusInternalServerError, "更新失败")
			return
		}
		client.Name = name
	}
	if req.Enabled != nil {
		if err := s.store.SetClientEnabled(r.Context(), id, u.ID, *req.Enabled); err != nil {
			apiError(w, http.StatusInternalServerError, "更新失败")
			return
		}
		client.Enabled = *req.Enabled
		if !*req.Enabled {
			s.hub.removeClient(client.ID, "client disabled")
			s.hub.terminateSessionsForClient(client.ID, "客户端已被停用")
		}
	}
	apps, _ := s.store.ListAppsByUser(r.Context(), u.ID)
	count := 0
	for _, a := range apps {
		if a.ClientID == client.ID {
			count++
		}
	}
	apiJSON(w, http.StatusOK, map[string]any{"client": s.clientDTO(client, count)})
}

func (s *Server) handleRotateClientToken(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := currentUser(r)
	client, err := s.store.GetClient(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && client.UserID != u.ID) {
		apiError(w, http.StatusNotFound, "客户端不存在")
		return
	}
	if err != nil {
		apiError(w, http.StatusInternalServerError, "服务器内部错误")
		return
	}
	token, err := auth.NewClientToken()
	if err != nil {
		apiError(w, http.StatusInternalServerError, "生成 Token 失败")
		return
	}
	if err := s.store.RotateClientToken(r.Context(), id, u.ID, auth.HashToken(token), auth.TokenHint(token)); err != nil {
		apiError(w, http.StatusInternalServerError, "更新 Token 失败")
		return
	}
	client.TokenHint = auth.TokenHint(token)
	s.hub.removeClient(client.ID, "token rotated")
	s.hub.terminateSessionsForClient(client.ID, "客户端 Token 已更新")
	apiJSON(w, http.StatusOK, map[string]any{"token": token, "client": s.clientDTO(client, 0)})
}

func (s *Server) handleDeleteClient(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := currentUser(r)
	err = s.store.DeleteClient(r.Context(), id, u.ID)
	if errors.Is(err, store.ErrNotFound) {
		apiError(w, http.StatusNotFound, "客户端不存在")
		return
	}
	if errors.Is(err, store.ErrClientHasApps) {
		apiError(w, http.StatusConflict, "该客户端仍被上游应用使用，请先删除相关应用")
		return
	}
	if err != nil {
		s.log.Error("delete client failed", "error", err)
		apiError(w, http.StatusInternalServerError, "删除失败")
		return
	}
	s.hub.removeClient(id, "client deleted")
	s.hub.terminateSessionsForClient(id, "客户端已被删除")
	apiJSON(w, http.StatusOK, map[string]any{"ok": true})
}
