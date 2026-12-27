package service

import (
	"cmp"
	"slices"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/dynamic_routing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
)

// A request-local resolution decision. The exact pool (including an empty
// pool) is shared by endpoint selection, pins, affinity and submission retries.
type VideoRoute struct {
	Scope        model.VideoPoolScope
	Resolution   string
	Pool         *model.VideoRoutingPool
	Default      *model.ModelRoutingPool
	UserDefaults map[int]model.UserChannelRoutingOverride
	reason       string
	choice       VideoCandidate
}

// At each layer an explicit default wins over a less specific owner's
// resolution pool. The normalized model is tried within the same owner.
func ResolveVideoRoute(scope model.VideoPoolScope, resolution string, overrides map[int]model.UserChannelRoutingOverride) (*VideoRoute, error) {
	children, err := model.VideoPoolsForRoute(scope.RoutingGroup, scope.Model, resolution, scope.UserID, scope.ServiceTypeID)
	if err != nil {
		return nil, err
	}
	route := &VideoRoute{Scope: scope, Resolution: resolution, reason: "inherited"}
	names := []string{scope.Model}
	if base := ratio_setting.RoutingMatchModelName(scope.Model); base != "" && base != scope.Model {
		names = append(names, base)
	}
	if scope.UserID > 0 {
		for _, name := range names {
			owner := model.VideoPoolScope{UserID: scope.UserID, RoutingGroup: scope.RoutingGroup, Model: name}
			if row := children[owner]; row != nil {
				route.Scope, route.Pool, route.reason = owner, row, "priority"
				return route, nil
			}
		}
		if len(overrides) > 0 {
			route.Scope.ServiceTypeID = 0
			route.UserDefaults = overrides
			route.Default, err = model.ResolveModelRoutingPool(scope.RoutingGroup, scope.Model, scope.ServiceTypeID)
			return route, err
		}
	}
	for _, typeID := range []int{scope.ServiceTypeID, 0} {
		for _, name := range names {
			owner := model.VideoPoolScope{ServiceTypeID: typeID, RoutingGroup: scope.RoutingGroup, Model: name}
			if row := children[owner]; row != nil {
				route.Scope, route.Pool, route.reason = owner, row, "priority"
				return route, nil
			}
		}
		for _, name := range names {
			parent, err := model.GetModelRoutingPoolForServiceType(scope.RoutingGroup, name, typeID)
			if err != nil {
				return nil, err
			}
			if parent != nil {
				route.Scope = model.VideoPoolScope{ServiceTypeID: typeID, RoutingGroup: scope.RoutingGroup, Model: name}
				route.Default = parent
				return route, nil
			}
		}
		if typeID == 0 {
			break
		}
	}
	route.Scope.UserID, route.Scope.ServiceTypeID = 0, 0
	return route, nil
}

func (p *RetryParam) videoRoute(group string) (*VideoRoute, error) {
	request := videoRequestFor(p.Ctx)
	if request == nil || group == "" || group == "auto" || common.GetContextKeyInt(p.Ctx, constant.ContextKeyTokenBoundChannelId) > 0 {
		return nil, nil
	}
	if policy := ParameterPolicy(p.Ctx); policy != nil {
		s, err := policy.Group(p.Ctx, group)
		if err != nil {
			return nil, err
		}
		if s.video != nil {
			request = s.video
		}
	}
	userID := common.GetContextKeyInt(p.Ctx, constant.ContextKeyUserId)
	key := videoRouteKey{group: group, name: p.ModelName, user: userID}
	if route := request.routes[key]; route != nil {
		return route, nil
	}
	binding, err := p.RoutingServiceType(group)
	if err != nil {
		return nil, err
	}
	scope := model.VideoPoolScope{UserID: userID, RoutingGroup: group, Model: p.ModelName}
	if binding != nil {
		scope.ServiceTypeID = binding.ServiceTypeID
	}
	defaults, err := p.defaultUserChannelRoutingForGroup(group)
	if err != nil {
		return nil, err
	}
	route, err := ResolveVideoRoute(scope, request.resolution, defaults)
	if err != nil {
		return nil, err
	}
	request.routes[key] = route
	return route, nil
}

func (v *VideoRoute) modelPool() *model.ModelRoutingPool {
	if v.Pool == nil {
		return v.Default
	}
	// Text TTFT/TPOT scheduling never runs for a video subpool.
	return &model.ModelRoutingPool{Tuning: &dynamic_routing_setting.Overrides{MediaRetry: v.Pool.MediaRetry}, ServiceTypeID: v.Pool.ServiceTypeID, RoutingGroup: v.Scope.RoutingGroup, Model: v.Scope.Model, Mode: model.RoutingModePriority, Channels: v.Pool.Channels, Revision: v.Pool.Revision}
}

type VideoCandidate struct {
	model.VideoChannelMetrics
	Priority int64   `json:"priority"`
	Weight   uint    `json:"weight"`
	State    string  `json:"state"`
	Score    float64 `json:"score,omitempty"`
	Rank     int     `json:"rank"`
}

type VideoPreview struct {
	Scope         model.VideoPoolScope `json:"scope"`
	Inherited     bool                 `json:"inherited"`
	Active        int                  `json:"active"`
	Full          bool                 `json:"full"`
	Candidates    []VideoCandidate     `json:"candidates"`
	WindowMinutes int                  `json:"window_minutes"`
	SampleLimit   int                  `json:"sample_limit"`
}

func (v *VideoRoute) Preview(candidates []model.Ability, now int64) (VideoPreview, error) {
	window := v.Pool.SampleWindowMinutes()
	view := VideoPreview{Scope: v.Scope, Inherited: v.Pool == nil, WindowMinutes: window, SampleLimit: model.VideoWindowLimit, Candidates: make([]VideoCandidate, 0, len(candidates))}
	metrics, active, err := model.VideoMetrics(v.Scope.MetricKey(v.Resolution), now, v.Pool)
	if err != nil {
		return view, err
	}
	view.Active = active
	view.Full = v.Pool != nil && v.Pool.MaxConcurrent > 0 && active >= v.Pool.MaxConcurrent
	for _, ability := range candidates {
		candidate := VideoCandidate{State: "priority", Weight: ability.Weight}
		candidate.ChannelID = ability.ChannelId
		if ability.Priority != nil {
			candidate.Priority = *ability.Priority
		}
		if m := metrics[ability.ChannelId]; m != nil {
			candidate.VideoChannelMetrics = *m
			delete(metrics, ability.ChannelId)
		}
		candidate.classify(v.Pool, now)
		view.Candidates = append(view.Candidates, candidate)
	}
	slices.SortFunc(view.Candidates, func(a, b VideoCandidate) int {
		if n := compareVideoCandidates(a, b); n != 0 {
			return n
		}
		return cmp.Compare(a.ChannelID, b.ChannelID)
	})
	for i := range view.Candidates {
		row := &view.Candidates[i]
		if row.State == "cooldown" || view.Full {
			continue
		}
		if i > 0 && compareVideoCandidates(view.Candidates[i-1], *row) == 0 {
			row.Rank = view.Candidates[i-1].Rank
		} else {
			row.Rank = i + 1
		}
	}
	// A disabled or retired channel still accounts for its real traffic
	// share and outstanding tasks. It must never be given a selectable rank.
	unavailable := len(view.Candidates)
	for _, m := range metrics {
		view.Candidates = append(view.Candidates, VideoCandidate{State: "unavailable", VideoChannelMetrics: *m})
	}
	slices.SortFunc(view.Candidates[unavailable:], func(a, b VideoCandidate) int { return cmp.Compare(a.ChannelID, b.ChannelID) })
	return view, nil
}

func (c *VideoCandidate) classify(pool *model.VideoRoutingPool, now int64) {
	if pool == nil {
		return
	}
	if c.CooldownUntilMS > now {
		c.State = "cooldown"
		return
	}
	if pool.Mode != model.RoutingModeSmart {
		return
	}
	if c.Samples < pool.MinSamples {
		c.State = "learning"
		return
	}
	// Estimated time per successful second: a slower reliable route can beat
	// a fast but unreliable one. A configured target is a soft preference.
	c.Score = successAdjustedTime(c.SecondsPerSecond, c.Successes, c.Failures)
	c.State = "measured"
	if pool.TargetSecondsPerSecond > 0 && c.SecondsPerSecond > pool.TargetSecondsPerSecond {
		c.State = "slow"
	}
}

func successAdjustedTime(mean float64, successes, failures int) float64 {
	return mean * float64(successes+failures) / float64(successes)
}

func compareVideoCandidates(a, b VideoCandidate) int {
	for _, state := range []string{"cooldown", "learning", "slow"} {
		if (a.State == state) != (b.State == state) {
			if a.State == state {
				return 1
			}
			return -1
		}
	}
	if n := cmp.Compare(a.Score, b.Score); n != 0 {
		return n
	}
	return cmp.Compare(b.Priority, a.Priority)
}

func (p *RetryParam) selectVideoChannel(group string, v *VideoRoute) (*model.Channel, bool, error) {
	// Basic priority pools need no observation query on the hot path.
	if v.Pool.Mode == model.RoutingModePriority && v.Pool.FailureThreshold == 0 && v.Pool.MaxConcurrent == 0 {
		channel, err := selectChannelWithCapacity(p, group, 0)
		return channel, channel == nil && len(p.AttemptedChannelIds) > 0, err
	}
	filters, err := p.SelectionFilters(group)
	if err != nil {
		return nil, false, err
	}
	candidates, err := model.ListChannelSelectionCandidates(group, p.ModelName, filters)
	if err != nil {
		return nil, false, err
	}
	if p.Capacity != nil {
		candidates = slices.DeleteFunc(candidates, func(a model.Ability) bool { _, blocked := p.Capacity.blocked[a.ChannelId]; return blocked })
	}
	if len(candidates) == 0 {
		return nil, len(p.AttemptedChannelIds) > 0, nil
	}
	view, err := v.Preview(candidates, time.Now().UnixMilli())
	if err != nil || view.Full {
		return nil, false, err
	}
	allowed := make(map[int]struct{})
	// Only route to the best currently eligible rank. Samples come from
	// normal submissions, including genuine retries and failover.
	for _, candidate := range view.Candidates {
		if candidate.Rank == 1 {
			allowed[candidate.ChannelID] = struct{}{}
			v.reason = candidate.State
		}
	}
	if len(allowed) == 0 {
		return nil, len(p.AttemptedChannelIds) > 0, nil
	}
	selected := *p
	selected.AllowedChannelIds = allowed
	channel, err := selectChannelWithCapacity(&selected, group, 0)
	if err == nil && channel != nil && v.Pool.Mode == model.RoutingModeSmart {
		for _, candidate := range view.Candidates {
			if candidate.ChannelID == channel.Id {
				v.choice = candidate
				break
			}
		}
	}
	return channel, channel == nil && len(p.AttemptedChannelIds) > 0, err
}

// A video request shares the channel/model rate window across resolutions.
// The subpool's in-flight limit is independent and lasts until task completion.
func HasVideoRouting(c *gin.Context) bool { return videoRequestFor(c) != nil }

const videoSnapshotKey = "video_routing_snapshot"

func VideoSnapshot(c *gin.Context) *model.VideoRouteSnapshot {
	value, _ := c.Get(videoSnapshotKey)
	snapshot, _ := value.(*model.VideoRouteSnapshot)
	return snapshot
}

// Reserve only at the actual submit boundary. Middleware preselection, preview,
// rejected requests and retry selection must never consume an extra slot.
func (p *RetryParam) BeginVideoSubmission(channelID int) (*model.VideoRouteSnapshot, error) {
	r := videoRequestFor(p.Ctx)
	if r == nil {
		return nil, nil
	}
	group := p.TokenGroup
	if group == "auto" {
		group = common.GetContextKeyString(p.Ctx, constant.ContextKeyAutoGroup)
	}
	v, err := p.videoRoute(group)
	if err != nil || v == nil {
		return nil, err
	}
	now := time.Now().UnixMilli()
	snapshot := &model.VideoRouteSnapshot{Scope: v.Scope, Resolution: r.resolution, Requested: r.requested, RequestedSeconds: max(0, r.seconds), Mode: model.RoutingModePriority, Inherited: v.Pool == nil, Reason: v.reason}
	p.Ctx.Set(videoSnapshotKey, snapshot)
	if v.Pool != nil {
		snapshot.Mode = v.Pool.Mode
		member, found := v.modelPool().ChannelByID(channelID)
		if !found || !member.Enabled {
			return nil, ErrGroupModelChannelDenied
		}
		if _, pinned, _ := GetChannelConstraints(p.Ctx).ResolvedPin(); pinned {
			snapshot.Reason = "pinned"
		} else if v.Pool.Mode == model.RoutingModeSmart {
			snapshot.TargetSecondsPerSecond = v.Pool.TargetSecondsPerSecond
			if v.choice.ChannelID == channelID {
				snapshot.SecondsPerSecond, snapshot.Score = v.choice.SecondsPerSecond, v.choice.Score
				snapshot.Samples = v.choice.Samples
			}
		}
		if v.Pool.FailureThreshold > 0 {
			preview, err := v.Preview([]model.Ability{{ChannelId: channelID}}, now)
			if err != nil {
				return nil, err
			}
			if preview.Full || preview.Candidates[0].State == "cooldown" {
				return nil, model.ErrVideoPoolBusy
			}
		}
	}
	attempt := &model.VideoRouteAttempt{PoolKey: v.Scope.MetricKey(r.resolution), ChannelID: channelID, StartedMS: now}
	if err := model.ReserveVideoAttempt(attempt, v.Pool); err != nil {
		if v.Pool != nil {
			return nil, err
		}
		// Metrics cannot make an inherited default route unavailable.
		common.SysError(common.LogText("observe default video route: %s", err.Error()))
		return snapshot, nil
	}
	snapshot.AttemptID = attempt.ID
	if attempt.ID%256 == 0 {
		if err := model.PruneVideoAttempts(now); err != nil {
			common.SysError(common.LogText("prune video observations: %s", err.Error()))
		}
	}
	return snapshot, nil
}

func FinishVideoSubmission(snapshot *model.VideoRouteSnapshot, failed bool) {
	if snapshot != nil {
		model.CloseVideoSubmission(snapshot.AttemptID, failed, time.Now().UnixMilli())
	}
}
