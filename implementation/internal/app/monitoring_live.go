package app

import (
	"context"
	"sort"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

// LiveUserInstanceView is a user's real-time sessions and accepted traffic on
// one Interface (Hysteria instance).
type LiveUserInstanceView struct {
	InstanceID             string  `json:"instance_id"`
	InstanceName           string  `json:"instance_name"`
	Sessions               int64   `json:"sessions"`
	UploadBytesPerSecond   float64 `json:"upload_bytes_per_second"`
	DownloadBytesPerSecond float64 `json:"download_bytes_per_second"`
	TxBytesWindow          int64   `json:"tx_bytes_window"`
	RxBytesWindow          int64   `json:"rx_bytes_window"`
}

// LiveUserView is one deduplicated user across one or all Interfaces.
type LiveUserView struct {
	UserID                 string                 `json:"user_id"`
	Username               string                 `json:"username"`
	Connected              bool                   `json:"connected"`
	Sessions               int64                  `json:"sessions"`
	UploadBytesPerSecond   float64                `json:"upload_bytes_per_second"`
	DownloadBytesPerSecond float64                `json:"download_bytes_per_second"`
	TxBytesWindow          int64                  `json:"tx_bytes_window"`
	RxBytesWindow          int64                  `json:"rx_bytes_window"`
	Instances              []LiveUserInstanceView `json:"instances"`
}

// LiveTrafficPoint is one hourly accepted-traffic history bucket.
type LiveTrafficPoint struct {
	BucketStart time.Time `json:"bucket_start"`
	TxBytes     int64     `json:"tx_bytes"`
	RxBytes     int64     `json:"rx_bytes"`
	TotalBytes  int64     `json:"total_bytes"`
}

// InterfaceLiveView is the authoritative live view of one Interface.
type InterfaceLiveView struct {
	InstanceID                  string             `json:"instance_id"`
	InstanceName                string             `json:"instance_name"`
	ServerID                    string             `json:"server_id"`
	ServerName                  string             `json:"server_name"`
	Status                      string             `json:"status"`
	SampledAt                   time.Time          `json:"sampled_at"`
	WindowSeconds               int                `json:"window_seconds"`
	OnlineObservedAt            *time.Time         `json:"online_observed_at,omitempty"`
	OnlineDataStale             bool               `json:"online_data_stale"`
	ConnectedUsers              int                `json:"connected_users"`
	ActiveSessions              int64              `json:"active_sessions"`
	TotalUploadBytesPerSecond   float64            `json:"total_upload_bytes_per_second"`
	TotalDownloadBytesPerSecond float64            `json:"total_download_bytes_per_second"`
	TxBytesWindow               int64              `json:"tx_bytes_window"`
	RxBytesWindow               int64              `json:"rx_bytes_window"`
	Users                       []LiveUserView     `json:"users"`
	History                     []LiveTrafficPoint `json:"history"`
}

// GlobalLiveView is the deduplicated live view across every Interface.
type GlobalLiveView struct {
	SampledAt                   time.Time           `json:"sampled_at"`
	WindowSeconds               int                 `json:"window_seconds"`
	OnlineDataStale             bool                `json:"online_data_stale"`
	StaleInterfaces             int                 `json:"stale_interfaces"`
	ConnectedUsers              int                 `json:"connected_users"`
	ActiveSessions              int64               `json:"active_sessions"`
	TotalUploadBytesPerSecond   float64             `json:"total_upload_bytes_per_second"`
	TotalDownloadBytesPerSecond float64             `json:"total_download_bytes_per_second"`
	TxBytesWindow               int64               `json:"tx_bytes_window"`
	RxBytesWindow               int64               `json:"rx_bytes_window"`
	Users                       []LiveUserView      `json:"users"`
	Interfaces                  []InterfaceLiveView `json:"interfaces"`
	History                     []LiveTrafficPoint  `json:"history"`
}

const liveWindowSeconds = 60

func (s *Service) buildInterfaceLiveViews(ctx context.Context, scope domain.TenantScope, filterInstanceID *domain.ID) ([]InterfaceLiveView, error) {
	now := s.now().UTC()
	windowStart := now.Add(-liveWindowSeconds * time.Second)
	historyStart := now.Add(-24 * time.Hour).Truncate(time.Hour)
	instances, err := s.store.Instances().List(ctx, scope, 1000)
	if err != nil {
		return nil, err
	}
	servers, _ := s.store.Servers().List(ctx, scope, 1000)
	serverNames := map[domain.ID]string{}
	for _, server := range servers {
		serverNames[server.ID] = server.Name
	}
	users, err := s.store.Users().List(ctx, scope, 10000)
	if err != nil {
		return nil, err
	}
	usernames := map[domain.ID]string{}
	for _, user := range users {
		usernames[user.ID] = user.Username
	}
	instancesByID := map[domain.ID]domain.HysteriaInstance{}
	var selected []domain.HysteriaInstance
	for _, inst := range instances {
		instancesByID[inst.ID] = inst
		if inst.Status == domain.InstanceDecommissioned || !inst.Enabled {
			continue
		}
		if filterInstanceID != nil && inst.ID != *filterInstanceID {
			continue
		}
		selected = append(selected, inst)
	}
	if filterInstanceID != nil && len(selected) == 0 {
		return nil, domain.NotFoundError("instance not found")
	}
	out := make([]InterfaceLiveView, 0, len(selected))
	for _, inst := range selected {
		view := InterfaceLiveView{
			InstanceID: string(inst.ID), InstanceName: inst.Name, ServerID: string(inst.ServerID),
			ServerName: serverNames[inst.ServerID], Status: string(inst.Status),
			SampledAt: now, WindowSeconds: liveWindowSeconds,
			Users: []LiveUserView{}, History: []LiveTrafficPoint{},
		}
		// Authoritative online sessions from Core /online observations.
		sessions, err := s.store.Accounting().ListOnlineSessions(ctx, scope, &inst.ID)
		if err != nil {
			return nil, err
		}
		byUser := map[domain.ID]*LiveUserView{}
		entryFor := func(uid domain.ID) *LiveUserView {
			item := byUser[uid]
			if item == nil {
				name := usernames[uid]
				if name == "" {
					name = string(uid)
				}
				item = &LiveUserView{UserID: string(uid), Username: name, Instances: []LiveUserInstanceView{}}
				byUser[uid] = item
			}
			return item
		}
		var latestObserved *time.Time
		for _, sess := range sessions {
			obs := sess.ObservedAt.UTC()
			if latestObserved == nil || obs.After(*latestObserved) {
				cp := obs
				latestObserved = &cp
			}
			if obs.After(now.Add(time.Second)) || now.Sub(obs) > s.cfg.AccountingOnlineFresh {
				continue
			}
			if sess.OnlineCount <= 0 {
				continue
			}
			item := entryFor(sess.UserID)
			if item.Sessions == 0 {
				item.Connected = true
			}
			item.Sessions += sess.OnlineCount
		}
		view.OnlineObservedAt = latestObserved
		onlineFresh := latestObserved != nil && !latestObserved.After(now.Add(time.Second)) && now.Sub(*latestObserved) <= s.cfg.AccountingOnlineFresh
		view.OnlineDataStale = !onlineFresh
		if !onlineFresh {
			// No fresh authoritative online evidence: do not present stale
			// session counts as live connections.
			for _, item := range byUser {
				item.Sessions = 0
				item.Connected = false
			}
		}
		// Accepted traffic deltas in the live window, per user.
		rows, err := s.store.Accounting().UsageDirectionTotalsByUserInstance(ctx, scope, nil, &inst.ID, &windowStart, &now)
		if err != nil {
			return nil, err
		}
		trafficByUser := map[domain.ID]domain.UsageUserDirectionTotal{}
		for _, row := range rows {
			if row.TxBytes == 0 && row.RxBytes == 0 {
				continue
			}
			trafficByUser[row.UserID] = row
			item := entryFor(row.UserID)
			item.TxBytesWindow += row.TxBytes
			item.RxBytesWindow += row.RxBytes
		}
		for uid, item := range byUser {
			row := trafficByUser[uid]
			up := float64(row.TxBytes) / float64(liveWindowSeconds)
			down := float64(row.RxBytes) / float64(liveWindowSeconds)
			item.UploadBytesPerSecond = up
			item.DownloadBytesPerSecond = down
			item.Instances = append(item.Instances, LiveUserInstanceView{
				InstanceID: string(inst.ID), InstanceName: inst.Name, Sessions: item.Sessions,
				UploadBytesPerSecond: up, DownloadBytesPerSecond: down,
				TxBytesWindow: row.TxBytes, RxBytesWindow: row.RxBytes,
			})
			if item.Sessions > 0 {
				item.Connected = true
				view.ConnectedUsers++
				view.ActiveSessions += item.Sessions
			}
			view.TxBytesWindow += item.TxBytesWindow
			view.RxBytesWindow += item.RxBytesWindow
			view.TotalUploadBytesPerSecond += item.UploadBytesPerSecond
			view.TotalDownloadBytesPerSecond += item.DownloadBytesPerSecond
		}
		for _, item := range byUser {
			view.Users = append(view.Users, *item)
		}
		sort.SliceStable(view.Users, func(i, j int) bool {
			si := view.Users[i].UploadBytesPerSecond + view.Users[i].DownloadBytesPerSecond
			sj := view.Users[j].UploadBytesPerSecond + view.Users[j].DownloadBytesPerSecond
			if si != sj {
				return si > sj
			}
			return view.Users[i].Username < view.Users[j].Username
		})
		// Accepted hourly history from retained usage buckets.
		buckets, err := s.store.Accounting().QueryUsageBuckets(ctx, scope, domain.UsageFilter{
			InstanceID: &inst.ID, From: &historyStart, To: &now,
		})
		if err != nil {
			return nil, err
		}
		history := map[time.Time]*LiveTrafficPoint{}
		for _, bucket := range buckets {
			ts := bucket.BucketStart.UTC().Truncate(time.Hour)
			pt := history[ts]
			if pt == nil {
				pt = &LiveTrafficPoint{BucketStart: ts}
				history[ts] = pt
			}
			pt.TxBytes += bucket.TxBytes
			pt.RxBytes += bucket.RxBytes
			pt.TotalBytes = pt.TxBytes + pt.RxBytes
		}
		for _, pt := range history {
			view.History = append(view.History, *pt)
		}
		sort.Slice(view.History, func(i, j int) bool { return view.History[i].BucketStart.Before(view.History[j].BucketStart) })
		out = append(out, view)
	}
	return out, nil
}

// GetMonitoringLive returns the global deduplicated live view across every
// Interface in the tenant. Counts come only from fresh authoritative Core
// /online observations; rates/totals come only from accepted usage deltas.
func (s *Service) GetMonitoringLive(ctx context.Context, principal *Principal) (GlobalLiveView, error) {
	var out GlobalLiveView
	if err := s.Authorize(ctx, principal, "monitoring:read"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	interfaces, err := s.buildInterfaceLiveViews(ctx, scope, nil)
	if err != nil {
		return out, err
	}
	now := s.now().UTC()
	out = GlobalLiveView{
		SampledAt: now, WindowSeconds: liveWindowSeconds,
		Users: []LiveUserView{}, Interfaces: interfaces, History: []LiveTrafficPoint{},
	}
	globalUsers := map[string]*LiveUserView{}
	globalHistory := map[time.Time]*LiveTrafficPoint{}
	for i := range interfaces {
		iv := &interfaces[i]
		if iv.OnlineDataStale {
			out.OnlineDataStale = true
			out.StaleInterfaces++
		}
		out.ActiveSessions += iv.ActiveSessions
		out.TxBytesWindow += iv.TxBytesWindow
		out.RxBytesWindow += iv.RxBytesWindow
		out.TotalUploadBytesPerSecond += iv.TotalUploadBytesPerSecond
		out.TotalDownloadBytesPerSecond += iv.TotalDownloadBytesPerSecond
		for _, u := range iv.Users {
			gu := globalUsers[u.UserID]
			if gu == nil {
				gu = &LiveUserView{
					UserID: u.UserID, Username: u.Username,
					Instances: []LiveUserInstanceView{},
				}
				globalUsers[u.UserID] = gu
			}
			gu.Sessions += u.Sessions
			gu.Connected = gu.Connected || u.Sessions > 0
			gu.TxBytesWindow += u.TxBytesWindow
			gu.RxBytesWindow += u.RxBytesWindow
			gu.UploadBytesPerSecond += u.UploadBytesPerSecond
			gu.DownloadBytesPerSecond += u.DownloadBytesPerSecond
			gu.Instances = append(gu.Instances, u.Instances...)
		}
		for _, pt := range iv.History {
			gh := globalHistory[pt.BucketStart]
			if gh == nil {
				gh = &LiveTrafficPoint{BucketStart: pt.BucketStart}
				globalHistory[pt.BucketStart] = gh
			}
			gh.TxBytes += pt.TxBytes
			gh.RxBytes += pt.RxBytes
			gh.TotalBytes = gh.TxBytes + gh.RxBytes
		}
	}
	for _, gu := range globalUsers {
		if gu.Sessions > 0 {
			out.ConnectedUsers++
		}
		out.Users = append(out.Users, *gu)
	}
	sort.SliceStable(out.Users, func(i, j int) bool {
		if out.Users[i].Sessions != out.Users[j].Sessions {
			return out.Users[i].Sessions > out.Users[j].Sessions
		}
		si := out.Users[i].UploadBytesPerSecond + out.Users[i].DownloadBytesPerSecond
		sj := out.Users[j].UploadBytesPerSecond + out.Users[j].DownloadBytesPerSecond
		if si != sj {
			return si > sj
		}
		return out.Users[i].Username < out.Users[j].Username
	})
	for _, pt := range globalHistory {
		out.History = append(out.History, *pt)
	}
	sort.Slice(out.History, func(i, j int) bool { return out.History[i].BucketStart.Before(out.History[j].BucketStart) })
	return out, nil
}

// GetInstanceLive returns the authoritative live view for one Interface.
func (s *Service) GetInstanceLive(ctx context.Context, principal *Principal, instanceID domain.ID) (InterfaceLiveView, error) {
	var out InterfaceLiveView
	if err := s.Authorize(ctx, principal, "instance:read"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	views, err := s.buildInterfaceLiveViews(ctx, scope, &instanceID)
	if err != nil {
		return out, err
	}
	if len(views) == 0 {
		return out, domain.NotFoundError("instance not found")
	}
	return views[0], nil
}

var _ store.ConnectionReservationFilter
