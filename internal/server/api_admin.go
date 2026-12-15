package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"p2page/internal/auth"
	"p2page/internal/protocol"
	"p2page/internal/store"
)

type inviteDTOType struct {
	ID        int64  `json:"id"`
	Code      string `json:"code"`
	Note      string `json:"note"`
	MaxUses   int    `json:"max_uses"`
	Uses      int    `json:"uses"`
	ExpiresAt any    `json:"expires_at"`
	Revoked   bool   `json:"revoked"`
	CreatedBy string `json:"created_by"`
	CreatedAt string `json:"created_at"`
}

func inviteDTO(inv *store.Invite) inviteDTOType {
	return inviteDTOType{
		ID:        inv.ID,
		Code:      inv.Code,
		Note:      inv.Note,
		MaxUses:   inv.MaxUses,
		Uses:      inv.Uses,
		ExpiresAt: formatUnixPtr(inv.ExpiresAt),
		Revoked:   inv.Revoked,
		CreatedBy: inv.CreatorUsername,
		CreatedAt: formatUnix(inv.CreatedAt),
	}
}

func (s *Server) handleListInvites(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListInvites(r.Context())
	if err != nil {
		s.log.Error("list invites failed", "error", err)
		apiError(w, http.StatusInternalServerError, "无法加载邀请码")
		return
	}
	out := make([]inviteDTOType, 0, len(list))
	for i := range list {
		out = append(out, inviteDTO(&list[i]))
	}
	apiJSON(w, http.StatusOK, map[string]any{"invites": out})
}

func (s *Server) handleCreateInvite(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	var req struct {
		Note           string `json:"note"`
		MaxUses        int    `json:"max_uses"`
		ExpiresInHours int    `json:"expires_in_hours"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	note := strings.TrimSpace(req.Note)
	if utf8.RuneCountInString(note) > 120 || strings.ContainsAny(note, "\x00\r\n\t") {
		apiError(w, http.StatusBadRequest, "备注不能超过 120 个字符且不能包含控制字符")
		return
	}
	if req.MaxUses < 0 || req.MaxUses > 10000 {
		apiError(w, http.StatusBadRequest, "最大使用次数必须在 0-10000 之间（0 表示不限）")
		return
	}
	if req.ExpiresInHours < 0 || req.ExpiresInHours > 24*365*5 {
		apiError(w, http.StatusBadRequest, "有效期超出允许范围")
		return
	}
	now := time.Now().Unix()
	var expiresAt *int64
	if req.ExpiresInHours > 0 {
		v := now + int64(req.ExpiresInHours)*3600
		expiresAt = &v
	}
	u := currentUser(r)
	var inv *store.Invite
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		code, genErr := auth.NewInviteCode()
		if genErr != nil {
			apiError(w, http.StatusInternalServerError, "生成邀请码失败")
			return
		}
		inv, err = s.store.CreateInvite(r.Context(), code, note, req.MaxUses, expiresAt, u.ID, now)
		if err == nil {
			break
		}
		if !errors.Is(err, store.ErrInviteCodeUsed) {
			break
		}
	}
	if err != nil {
		s.log.Error("create invite failed", "error", err)
		apiError(w, http.StatusInternalServerError, "创建邀请码失败")
		return
	}
	inv.CreatorUsername = u.Username
	apiJSON(w, http.StatusCreated, map[string]any{"invite": inviteDTO(inv)})
}

func (s *Server) handleRevokeInvite(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	err = s.store.RevokeInvite(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		apiError(w, http.StatusNotFound, "邀请码不存在")
		return
	}
	if err != nil {
		apiError(w, http.StatusInternalServerError, "操作失败")
		return
	}
	apiJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteInvite(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	err = s.store.DeleteInvite(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		apiError(w, http.StatusNotFound, "邀请码不存在")
		return
	}
	if err != nil {
		apiError(w, http.StatusInternalServerError, "删除失败")
		return
	}
	apiJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListUserSummaries(r.Context())
	if err != nil {
		s.log.Error("list users failed", "error", err)
		apiError(w, http.StatusInternalServerError, "无法加载用户列表")
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, u := range list {
		out = append(out, map[string]any{
			"id":           u.ID,
			"username":     u.Username,
			"display_name": u.DisplayName,
			"role":         u.Role,
			"disabled":     u.Disabled,
			"created_at":   formatUnix(u.CreatedAt),
			"client_count": u.ClientCount,
			"app_count":    u.AppCount,
		})
	}
	apiJSON(w, http.StatusOK, map[string]any{"users": out})
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		DisplayName *string `json:"display_name"`
		Role        *string `json:"role"`
		Disabled    *bool   `json:"disabled"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.DisplayName == nil && req.Role == nil && req.Disabled == nil {
		apiError(w, http.StatusBadRequest, "没有需要更新的内容")
		return
	}
	target, err := s.store.GetUserByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		apiError(w, http.StatusNotFound, "用户不存在")
		return
	}
	if err != nil {
		apiError(w, http.StatusInternalServerError, "服务器内部错误")
		return
	}
	actor := currentUser(r)
	newName := target.DisplayName
	newRole := target.Role
	newDisabled := target.Disabled
	if req.DisplayName != nil {
		n, err := validateDisplayName(*req.DisplayName)
		if err != nil {
			apiError(w, http.StatusBadRequest, err.Error())
			return
		}
		newName = n
	}
	if req.Role != nil {
		if *req.Role != "admin" && *req.Role != "user" {
			apiError(w, http.StatusBadRequest, "无效的角色")
			return
		}
		newRole = *req.Role
	}
	if req.Disabled != nil {
		newDisabled = *req.Disabled
	}
	if target.ID == actor.ID {
		if newRole != "admin" || newDisabled {
			apiError(w, http.StatusBadRequest, "不能停用或降级当前登录的管理员账号")
			return
		}
	}
	wasEnabledAdmin := target.Role == "admin" && !target.Disabled
	willBeEnabledAdmin := newRole == "admin" && !newDisabled
	if wasEnabledAdmin && !willBeEnabledAdmin {
		count, err := s.store.CountEnabledAdmins(r.Context())
		if err != nil {
			apiError(w, http.StatusInternalServerError, "服务器内部错误")
			return
		}
		if count <= 1 {
			apiError(w, http.StatusBadRequest, "系统至少需要保留一个可用的管理员账号")
			return
		}
	}
	if err := s.store.UpdateUserAdmin(r.Context(), target.ID, newName, newRole, newDisabled, time.Now().Unix()); err != nil {
		apiError(w, http.StatusInternalServerError, "更新用户失败")
		return
	}
	if newDisabled && !target.Disabled {
		_ = s.store.DeleteUserSessions(r.Context(), target.ID)
		s.disconnectUser(target.ID, "账号已被停用")
	}
	target.DisplayName = newName
	target.Role = newRole
	target.Disabled = newDisabled
	apiJSON(w, http.StatusOK, map[string]any{"user": userDTO(target)})
}

func (s *Server) handleResetUserPassword(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		NewPassword string `json:"new_password"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	actor := currentUser(r)
	if id == actor.ID {
		apiError(w, http.StatusBadRequest, "请在账户设置中修改自己的密码")
		return
	}
	if err := auth.ValidatePassword(req.NewPassword); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	target, err := s.store.GetUserByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		apiError(w, http.StatusNotFound, "用户不存在")
		return
	}
	if err != nil {
		apiError(w, http.StatusInternalServerError, "服务器内部错误")
		return
	}
	hash, err := s.hashPassword(req.NewPassword)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "服务器内部错误")
		return
	}
	if err := s.store.UpdateUserPassword(r.Context(), target.ID, hash, time.Now().Unix()); err != nil {
		apiError(w, http.StatusInternalServerError, "重置密码失败")
		return
	}
	_ = s.store.DeleteUserSessions(r.Context(), target.ID)
	apiJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	actor := currentUser(r)
	if id == actor.ID {
		apiError(w, http.StatusBadRequest, "不能删除当前登录的账号")
		return
	}
	target, err := s.store.GetUserByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		apiError(w, http.StatusNotFound, "用户不存在")
		return
	}
	if err != nil {
		apiError(w, http.StatusInternalServerError, "服务器内部错误")
		return
	}
	if target.Role == "admin" && !target.Disabled {
		count, err := s.store.CountEnabledAdmins(r.Context())
		if err != nil {
			apiError(w, http.StatusInternalServerError, "服务器内部错误")
			return
		}
		if count <= 1 {
			apiError(w, http.StatusBadRequest, "系统至少需要保留一个可用的管理员账号")
			return
		}
	}
	if err := s.store.DeleteUser(r.Context(), id); err != nil {
		apiError(w, http.StatusInternalServerError, "删除用户失败")
		return
	}
	s.disconnectUser(id, "账号已被删除")
	apiJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) disconnectUser(userID int64, message string) {
	s.hub.terminateSessionsForUser(userID, message)
	s.hub.kickUserClients(userID, message)
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	var custom bool
	if raw, err := s.store.GetSetting(r.Context(), settingDefaultICE); err == nil {
		var list []protocol.IceServer
		if json.Unmarshal([]byte(raw), &list) == nil && len(list) > 0 {
			custom = true
		}
	}
	apiJSON(w, http.StatusOK, map[string]any{
		"default_ice_servers": s.defaultICEServers(r.Context()),
		"builtin_ice_servers": s.builtinICEServers(),
		"is_custom":           custom,
	})
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	var req struct {
		ICEServers []protocol.IceServer `json:"ice_servers"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	normalized, err := protocol.NormalizeICEServers(req.ICEServers)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	b, err := json.Marshal(normalized)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "保存失败")
		return
	}
	if err := s.store.SetSetting(r.Context(), settingDefaultICE, string(b)); err != nil {
		s.log.Error("save settings failed", "error", err)
		apiError(w, http.StatusInternalServerError, "保存设置失败")
		return
	}
	apiJSON(w, http.StatusOK, map[string]any{
		"default_ice_servers": s.defaultICEServers(r.Context()),
		"builtin_ice_servers": s.builtinICEServers(),
		"is_custom":           len(normalized) > 0,
	})
}
