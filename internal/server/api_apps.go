package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"p2page/internal/auth"
	"p2page/internal/protocol"
	"p2page/internal/store"
)

type appDTOType struct {
	ID                  int64                `json:"id"`
	Appname             string               `json:"appname"`
	DisplayName         string               `json:"display_name"`
	ClientID            int64                `json:"client_id"`
	ClientName          string               `json:"client_name"`
	ClientOnline        bool                 `json:"client_online"`
	UpstreamURL         string               `json:"upstream_url"`
	IsPublic            bool                 `json:"is_public"`
	ICEServers          []protocol.IceServer `json:"ice_servers"`
	EffectiveICEServers []protocol.IceServer `json:"effective_ice_servers"`
	UsesDefaultICE      bool                 `json:"uses_default_ice"`
	AppURL              string               `json:"app_url"`
	CreatedAt           string               `json:"created_at"`
	UpdatedAt           string               `json:"updated_at"`
}

func validateUpstreamURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("请填写上游地址")
	}
	if len(raw) > 512 {
		return "", errors.New("上游地址过长")
	}
	if strings.ContainsAny(raw, "\x00\r\n\t ") {
		return "", errors.New("上游地址不能包含空白或控制字符")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("上游地址格式不正确")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", errors.New("上游地址必须以 http:// 或 https:// 开头")
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", errors.New("上游地址缺少主机名")
	}
	if u.User != nil {
		return "", errors.New("上游地址不能包含用户名或密码")
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", errors.New("上游地址不能包含查询参数或片段")
	}
	p := u.Path
	if p == "" {
		p = "/"
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." || seg == "." {
			return "", errors.New("上游地址路径不能包含 . 或 ..")
		}
	}
	p = path.Clean(p)
	if p == "/" {
		p = ""
	} else {
		p = strings.TrimRight(p, "/")
	}
	normalized := url.URL{Scheme: scheme, Host: strings.ToLower(u.Host), Path: p}
	return normalized.String(), nil
}

func (s *Server) appDTO(app *store.App, ownerUsername string, clients map[int64]*store.Client) appDTOType {
	var custom []protocol.IceServer
	if app.ICEServersJSON != "" {
		_ = json.Unmarshal([]byte(app.ICEServersJSON), &custom)
	}
	if custom == nil {
		custom = []protocol.IceServer{}
	}
	dto := appDTOType{
		ID:                  app.ID,
		Appname:             app.Appname,
		DisplayName:         app.DisplayName,
		ClientID:            app.ClientID,
		UpstreamURL:         app.UpstreamURL,
		IsPublic:            app.IsPublic,
		ICEServers:          custom,
		EffectiveICEServers: s.effectiveAppICE(context.Background(), app),
		UsesDefaultICE:      len(custom) == 0,
		AppURL:              s.cfg.AppURL(app.Appname, ownerUsername),
		CreatedAt:           formatUnix(app.CreatedAt),
		UpdatedAt:           formatUnix(app.UpdatedAt),
	}
	if c, ok := clients[app.ClientID]; ok && c != nil {
		dto.ClientName = c.Name
		dto.ClientOnline = c.Enabled && s.hub.clientOnline(c.ID)
	}
	return dto
}

func (s *Server) loadClientMap(r *http.Request, userID int64) (map[int64]*store.Client, error) {
	clients, err := s.store.ListClientsByUser(r.Context(), userID)
	if err != nil {
		return nil, err
	}
	m := make(map[int64]*store.Client, len(clients))
	for i := range clients {
		m[clients[i].ID] = &clients[i]
	}
	return m, nil
}

func (s *Server) handleListApps(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	apps, err := s.store.ListAppsByUser(r.Context(), u.ID)
	if err != nil {
		s.log.Error("list apps failed", "error", err)
		apiError(w, http.StatusInternalServerError, "无法加载应用列表")
		return
	}
	clients, err := s.loadClientMap(r, u.ID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "服务器内部错误")
		return
	}
	out := make([]appDTOType, 0, len(apps))
	for i := range apps {
		out = append(out, s.appDTO(&apps[i], u.Username, clients))
	}
	apiJSON(w, http.StatusOK, map[string]any{"apps": out})
}

type appInput struct {
	Appname     string               `json:"appname"`
	DisplayName string               `json:"display_name"`
	ClientID    int64                `json:"client_id"`
	UpstreamURL string               `json:"upstream_url"`
	IsPublic    *bool                `json:"is_public"`
	ICEServers  []protocol.IceServer `json:"ice_servers"`
}

type validatedApp struct {
	appname     string
	displayName string
	clientID    int64
	upstreamURL string
	isPublic    bool
	iceJSON     string
}

func (s *Server) validateAppInput(r *http.Request, userID int64, in appInput) (*validatedApp, error) {
	appname, err := auth.NormalizeAppname(in.Appname)
	if err != nil {
		return nil, err
	}
	displayName, err := validateHumanName(in.DisplayName, "显示名称")
	if err != nil {
		return nil, err
	}
	if in.ClientID <= 0 {
		return nil, errors.New("请选择所属客户端")
	}
	client, err := s.store.GetClient(r.Context(), in.ClientID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && client.UserID != userID) {
		return nil, errors.New("所选客户端不存在")
	}
	if err != nil {
		return nil, errors.New("无法校验客户端")
	}
	upstream, err := validateUpstreamURL(in.UpstreamURL)
	if err != nil {
		return nil, err
	}
	if in.IsPublic == nil {
		return nil, errors.New("请选择应用访问权限")
	}
	ice, err := protocol.NormalizeICEServers(in.ICEServers)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(ice)
	if err != nil {
		return nil, err
	}
	return &validatedApp{
		appname:     appname,
		displayName: displayName,
		clientID:    in.ClientID,
		upstreamURL: upstream,
		isPublic:    *in.IsPublic,
		iceJSON:     string(b),
	}, nil
}

func (s *Server) handleCreateApp(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	var in appInput
	if err := decodeJSONBody(w, r, &in); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := currentUser(r)
	valid, err := s.validateAppInput(r, u.ID, in)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	existing, _ := s.store.ListAppsByUser(r.Context(), u.ID)
	if len(existing) >= 200 {
		apiError(w, http.StatusBadRequest, "每个账号最多添加 200 个应用")
		return
	}
	now := time.Now().Unix()
	app := &store.App{
		UserID:         u.ID,
		ClientID:       valid.clientID,
		Appname:        valid.appname,
		DisplayName:    valid.displayName,
		UpstreamURL:    valid.upstreamURL,
		IsPublic:       valid.isPublic,
		ICEServersJSON: valid.iceJSON,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	created, err := s.store.CreateApp(r.Context(), app)
	if errors.Is(err, store.ErrAppnameTaken) {
		apiError(w, http.StatusConflict, "该应用名称已被使用，请更换一个应用名称")
		return
	}
	if err != nil {
		s.log.Error("create app failed", "error", err)
		apiError(w, http.StatusInternalServerError, "创建应用失败")
		return
	}
	clients, _ := s.loadClientMap(r, u.ID)
	apiJSON(w, http.StatusCreated, map[string]any{"app": s.appDTO(created, u.Username, clients)})
}

func (s *Server) handleUpdateApp(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	var in appInput
	if err := decodeJSONBody(w, r, &in); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := currentUser(r)
	app, err := s.store.GetApp(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && app.UserID != u.ID) {
		apiError(w, http.StatusNotFound, "应用不存在")
		return
	}
	if err != nil {
		apiError(w, http.StatusInternalServerError, "服务器内部错误")
		return
	}
	valid, err := s.validateAppInput(r, u.ID, in)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	changed := app.Appname != valid.appname || app.DisplayName != valid.displayName ||
		app.ClientID != valid.clientID || app.UpstreamURL != valid.upstreamURL ||
		app.IsPublic != valid.isPublic || app.ICEServersJSON != valid.iceJSON
	app.Appname = valid.appname
	app.DisplayName = valid.displayName
	app.ClientID = valid.clientID
	app.UpstreamURL = valid.upstreamURL
	app.IsPublic = valid.isPublic
	app.ICEServersJSON = valid.iceJSON
	app.UpdatedAt = time.Now().Unix()
	if err := s.store.UpdateApp(r.Context(), app); err != nil {
		if errors.Is(err, store.ErrAppnameTaken) {
			apiError(w, http.StatusConflict, "该应用名称已被使用，请更换一个应用名称")
			return
		}
		s.log.Error("update app failed", "error", err)
		apiError(w, http.StatusInternalServerError, "更新应用失败")
		return
	}
	if changed {
		s.hub.terminateSessionsForApp(app.ID, "应用配置已更新，请重新加载")
	}
	clients, _ := s.loadClientMap(r, u.ID)
	apiJSON(w, http.StatusOK, map[string]any{"app": s.appDTO(app, u.Username, clients)})
}

func (s *Server) handleDeleteApp(w http.ResponseWriter, r *http.Request) {
	if !s.checkRequestOrigin(w, r) {
		return
	}
	id, err := parsePathID(r)
	if err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	u := currentUser(r)
	err = s.store.DeleteApp(r.Context(), id, u.ID)
	if errors.Is(err, store.ErrNotFound) {
		apiError(w, http.StatusNotFound, "应用不存在")
		return
	}
	if err != nil {
		s.log.Error("delete app failed", "error", err)
		apiError(w, http.StatusInternalServerError, "删除应用失败")
		return
	}
	s.hub.terminateSessionsForApp(id, "应用已被删除")
	apiJSON(w, http.StatusOK, map[string]any{"ok": true})
}
