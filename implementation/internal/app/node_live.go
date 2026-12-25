package app

import (
	"context"
	"sort"
	"time"

	"h2mp.local/h2mp/internal/domain"
)

// NodeLiveUserView is one user's live connection and traffic rate on a node.
type NodeLiveUserView struct {
	UserID                 string   `json:"user_id"`
	Username               string   `json:"username"`
	Instances              []string `json:"instances"`
	OnlineConnections      int64    `json:"online_connections"`
	UploadBytesPerSecond   float64  `json:"upload_bytes_per_second"`
	DownloadBytesPerSecond float64  `json:"download_bytes_per_second"`
	TxBytesWindow          int64    `json:"tx_bytes_window"`
	RxBytesWindow          int64    `json:"rx_bytes_window"`
}

// NodeLiveView summarizes live usage and connected users for one node/server.
type NodeLiveView struct {
	ServerID                    string             `json:"server_id"`
	ServerName                  string             `json:"server_name"`
	SampledAt                   time.Time          `json:"sampled_at"`
	WindowSeconds               int                `json:"window_seconds"`
	ConnectedUsers              int                `json:"connected_users"`
	ConnectedConnections        int64              `json:"connected_connections"`
	TotalUploadBytesPerSecond   float64            `json:"total_upload_bytes_per_second"`
	TotalDownloadBytesPerSecond float64            `json:"total_download_bytes_per_second"`
	OnlineObservedAt            *time.Time         `json:"online_observed_at,omitempty"`
	OnlineDataStale             bool               `json:"online_data_stale"`
	Users                       []NodeLiveUserView `json:"users"`
}

func (s *Service) GetServerLive(ctx context.Context, principal *Principal, serverID domain.ID) (NodeLiveView, error) {
	var out NodeLiveView
	if err := s.Authorize(ctx, principal, "server:read"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	servers, err := s.store.Servers().List(ctx, scope, 1000)
	if err != nil {
		return out, err
	}
	var server *domain.Server
	for i := range servers {
		if servers[i].ID == serverID {
			server = &servers[i]
			break
		}
	}
	if server == nil {
		return out, domain.NotFoundError("server not found")
	}
	instances, err := s.store.Instances().List(ctx, scope, 1000)
	if err != nil {
		return out, err
	}
	instanceNames := map[domain.ID]string{}
	for _, inst := range instances {
		if inst.ServerID == serverID && inst.Status != domain.InstanceDecommissioned {
			instanceNames[inst.ID] = inst.Name
		}
	}
	now := s.now().UTC()
	const windowSeconds = 60
	windowStart := now.Add(-windowSeconds * time.Second)
	out = NodeLiveView{
		ServerID: string(server.ID), ServerName: server.Name, SampledAt: now,
		WindowSeconds: windowSeconds, Users: []NodeLiveUserView{},
	}
	users := map[domain.ID]*NodeLiveUserView{}
	ensureUser := func(uid domain.ID) *NodeLiveUserView {
		item := users[uid]
		if item == nil {
			item = &NodeLiveUserView{UserID: string(uid), Username: string(uid), Instances: []string{}}
			users[uid] = item
		}
		return item
	}
	instanceSeen := map[domain.ID]map[domain.ID]bool{}
	addInstance := func(uid, instID domain.ID) {
		name := instanceNames[instID]
		if name == "" {
			return
		}
		set := instanceSeen[uid]
		if set == nil {
			set = map[domain.ID]bool{}
			instanceSeen[uid] = set
		}
		if !set[instID] {
			set[instID] = true
			ensureUser(uid).Instances = append(ensureUser(uid).Instances, name)
		}
	}
	sessions, err := s.store.Accounting().ListOnlineSessions(ctx, scope, nil)
	if err != nil {
		return out, err
	}
	var latestObserved *time.Time
	for _, session := range sessions {
		if _, ok := instanceNames[session.InstanceID]; !ok {
			continue
		}
		obs := session.ObservedAt.UTC()
		if latestObserved == nil || obs.After(*latestObserved) {
			cp := obs
			latestObserved = &cp
		}
		fresh := !obs.After(now.Add(time.Second)) && now.Sub(obs) <= s.cfg.AccountingOnlineFresh
		if !fresh {
			out.OnlineDataStale = true
			continue
		}
		if session.OnlineCount <= 0 {
			continue
		}
		item := ensureUser(session.UserID)
		item.OnlineConnections += session.OnlineCount
		addInstance(session.UserID, session.InstanceID)
	}
	out.OnlineObservedAt = latestObserved
	if latestObserved != nil && now.Sub(*latestObserved) > s.cfg.AccountingOnlineFresh {
		out.OnlineDataStale = true
	}
	rows, err := s.store.Accounting().UsageDirectionTotalsByUser(ctx, scope, nil, &serverID, &windowStart, &now)
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		if row.TxBytes == 0 && row.RxBytes == 0 {
			continue
		}
		item := ensureUser(row.UserID)
		item.TxBytesWindow += row.TxBytes
		item.RxBytesWindow += row.RxBytes
		item.UploadBytesPerSecond = float64(item.TxBytesWindow) / float64(windowSeconds)
		item.DownloadBytesPerSecond = float64(item.RxBytesWindow) / float64(windowSeconds)
	}
	for uid, item := range users {
		if user, getErr := s.store.Users().Get(ctx, scope, uid); getErr == nil {
			item.Username = user.Username
		}
		if item.Instances == nil {
			item.Instances = []string{}
		}
		if item.OnlineConnections > 0 {
			out.ConnectedUsers++
			out.ConnectedConnections += item.OnlineConnections
		}
		out.TotalUploadBytesPerSecond += item.UploadBytesPerSecond
		out.TotalDownloadBytesPerSecond += item.DownloadBytesPerSecond
	}
	out.Users = make([]NodeLiveUserView, 0, len(users))
	for _, item := range users {
		sort.Strings(item.Instances)
		out.Users = append(out.Users, *item)
	}
	sort.SliceStable(out.Users, func(i, j int) bool {
		si := out.Users[i].UploadBytesPerSecond + out.Users[i].DownloadBytesPerSecond
		sj := out.Users[j].UploadBytesPerSecond + out.Users[j].DownloadBytesPerSecond
		if si != sj {
			return si > sj
		}
		return out.Users[i].Username < out.Users[j].Username
	})
	return out, nil
}
