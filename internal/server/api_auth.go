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

type userDTOType struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
	Disabled    bool   `json:"disabled"`
	CreatedAt   string `json:"created_at"`
	IsAdmin     bool   `json:"is_admin"`
}

func userDTO(u *store.User) userDTOType {
	return userDTOType{
		ID:          u.ID,
		Username:    u.Username,
		DisplayName: u.DisplayName,
		Role:        u.Role,
		Disabled:    u.Disabled,
		CreatedAt:   formatUnix(u.CreatedAt),
		IsAdmin:     u.IsAdmin(),
	}
}

func validateDisplayName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("显示名不能为空")
	}
	if utf8.RuneCountInString(name) > 64 {
		return "", errors.New("显示名不能超过 64 个字符")
	}
	if strings.ContainsAny(name, "\x00\r\n\t") {
		return "", errors.New("显示名不能包含控制字符")
	}
	return name, nil
}

func (s *Server) handlePublicConfig(w http.ResponseWriter, r *http.Request) {
	apiJSON(w, http.StatusOK, map[string]any{
		"domain":               s.cfg.Domain,
		"public_url":           s.cfg.PublicURL(),
		"public_scheme":        s.cfg.PublicScheme,
		"public_port":          s.cfg.PublicPort,
		"registration_enabled": true,
		"registration_mode":    "invite",
		"version":              s.cfg.Version,
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	ip := clientIP(r)
	if !s.allowLimited(w, s.loginIPRL, "login-ip:"+ip, "登录尝试过于频繁，请稍后再试") {
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	username, err := auth.NormalizeUsername(req.Username)
	if err != nil {
		apiError(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	if !s.allowLimited(w, s.loginUserRL, "login-user:"+ip+"|"+username, "登录尝试过于频繁，请稍后再试") {
		return
	}
	var user *store.User
	user, err = s.store.GetUserByUsername(r.Context(), username)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.log.Error("login lookup failed", "error", err)
		apiError(w, http.StatusInternalServerError, "服务器内部错误")
		return
	}
	if user == nil {
		// Spend comparable CPU on a dummy hash to reduce username enumeration.
		_ = s.verifyPassword(req.Password, s.dummyHash)
		apiError(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	if len(req.Password) > 256 || !s.verifyPassword(req.Password, user.PasswordHash) {
		apiError(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	if user.Disabled {
		apiError(w, http.StatusForbidden, "账号已停用，请联系管理员")
		return
	}
	if auth.NeedsPasswordRehash(user.PasswordHash) {
		if newHash, err := s.hashPassword(req.Password); err == nil {
			now := time.Now().Unix()
			if err := s.store.UpdateUserPassword(r.Context(), user.ID, newHash, now); err == nil {
				user.PasswordHash = newHash
			}
		}
	}
	if err := s.issueSession(w, r, user.ID); err != nil {
		s.log.Error("issue session failed", "error", err)
		apiError(w, http.StatusInternalServerError, "无法创建登录会话")
		return
	}
	apiJSON(w, http.StatusOK, map[string]any{"user": userDTO(user)})
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	if !s.allowLimited(w, s.registerRL, "register-ip:"+clientIP(r), "注册尝试过于频繁，请稍后再试") {
		return
	}
	var req struct {
		InviteCode  string `json:"invite_code"`
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	code := auth.NormalizeInviteCode(req.InviteCode)
	if code == "" {
		apiError(w, http.StatusBadRequest, "请输入邀请码")
		return
	}
	username, err := auth.NormalizeUsername(req.Username)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	displayName := req.DisplayName
	if strings.TrimSpace(displayName) == "" {
		displayName = username
	}
	displayName, err = validateDisplayName(displayName)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := auth.ValidatePassword(req.Password); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	hash, err := s.hashPassword(req.Password)
	if err != nil {
		s.log.Error("password hash failed", "error", err)
		apiError(w, http.StatusInternalServerError, "服务器内部错误")
		return
	}
	user, err := s.store.RegisterWithInvite(r.Context(), code, username, displayName, hash, time.Now().Unix())
	if err != nil {
		switch {
		case errors.Is(err, store.ErrInviteInvalid):
			apiError(w, http.StatusBadRequest, "邀请码无效、已过期或已用完")
		case errors.Is(err, store.ErrUsernameTaken):
			apiError(w, http.StatusConflict, "该用户名已被使用")
		default:
			s.log.Error("register failed", "error", err)
			apiError(w, http.StatusInternalServerError, "注册失败，请稍后再试")
		}
		return
	}
	if err := s.issueSession(w, r, user.ID); err != nil {
		s.log.Error("issue session failed", "error", err)
		apiError(w, http.StatusInternalServerError, "账号已创建，但自动登录失败，请手动登录")
		return
	}
	apiJSON(w, http.StatusCreated, map[string]any{"user": userDTO(user)})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		_ = s.store.DeleteSession(r.Context(), auth.HashToken(c.Value))
	}
	s.clearSessionCookie(w, r)
	apiJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	apiJSON(w, http.StatusOK, map[string]any{"user": userDTO(currentUser(r))})
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	apiJSON(w, http.StatusOK, map[string]any{
		"user":                userDTO(u),
		"domain":              s.cfg.Domain,
		"public_url":          s.cfg.PublicURL(),
		"public_scheme":       s.cfg.PublicScheme,
		"public_port":         s.cfg.PublicPort,
		"app_host_suffix":     "-" + u.Username + "." + s.cfg.hostWithPort(),
		"default_ice_servers": s.defaultICEServers(r.Context()),
		"builtin_ice_servers": s.builtinICEServers(),
		"version":             s.cfg.Version,
	})
}

func (s *Server) handleUpdateMe(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	var req struct {
		DisplayName string `json:"display_name"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	name, err := validateDisplayName(req.DisplayName)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := currentUser(r)
	if err := s.store.UpdateUserProfile(r.Context(), u.ID, name, time.Now().Unix()); err != nil {
		s.log.Error("update profile failed", "error", err)
		apiError(w, http.StatusInternalServerError, "更新失败")
		return
	}
	u.DisplayName = name
	apiJSON(w, http.StatusOK, map[string]any{"user": userDTO(u)})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSONBody(w, r, &req); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := auth.ValidatePassword(req.NewPassword); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := currentUser(r)
	if len(req.CurrentPassword) > 256 || !s.verifyPassword(req.CurrentPassword, u.PasswordHash) {
		apiError(w, http.StatusBadRequest, "当前密码不正确")
		return
	}
	hash, err := s.hashPassword(req.NewPassword)
	if err != nil {
		s.log.Error("password hash failed", "error", err)
		apiError(w, http.StatusInternalServerError, "服务器内部错误")
		return
	}
	now := time.Now().Unix()
	if err := s.store.UpdateUserPassword(r.Context(), u.ID, hash, now); err != nil {
		s.log.Error("update password failed", "error", err)
		apiError(w, http.StatusInternalServerError, "修改密码失败")
		return
	}
	if sess := currentSession(r); sess != nil {
		_ = s.store.DeleteOtherUserSessions(r.Context(), u.ID, sess.TokenHash)
	}
	apiJSON(w, http.StatusOK, map[string]any{"ok": true})
}
