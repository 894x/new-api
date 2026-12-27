package model

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestParameterPolicyLegacyVersionIsolation(t *testing.T) {
	common.OptionMapRWMutex.Lock()
	previous := common.OptionMap
	common.OptionMap = make(map[string]string)
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		common.OptionMap = previous
		common.OptionMapRWMutex.Unlock()
	})
	key := modelRequestPolicyKey("version-test")
	const legacy = `"model":"version-test","parameter_capabilities":{"defaults":{"temperature":{"max":1,"on_violation":"clamp","participate_in_selection":true}}}`
	for _, prefix := range []string{"", `"policy_version":1,`} {
		body := "{" + prefix + legacy + "}"
		require.NoError(t, updateOptionMap(key, body))
		rule := GetModelRequestPolicy("version-test")
		require.NotNil(t, rule)
		encoded, err := common.Marshal(rule)
		require.NoError(t, err)
		assert.JSONEq(t, body, string(encoded))
		require.NoError(t, updateOptionMap("UserRequestPolicy.42", `[{`+prefix+`"routing_group":"alpha",`+legacy+`}] `))
		assert.Equal(t, rule, GetUserRequestPolicy(42, "alpha", "version-test"))
		require.NoError(t, (&Channel{OtherSettings: body}).ValidateSettings())
	}
	before := maps.Clone(common.OptionMap)
	for _, version := range []int{-1, 2, 3} {
		value := fmt.Sprintf(`{"policy_version":%d,"model":"version-test"}`, version)
		assert.Error(t, updateOptionMap(key, value))
		assert.Error(t, updateOptionMap("UserRequestPolicy.42", "["+value+"]"))
		assert.Error(t, (&Channel{OtherSettings: value}).ValidateSettings())
		assert.Error(t, SaveModelRequestPolicy(ModelRequestPolicy{PolicyVersion: version, Model: "version-test"}))
		assert.Error(t, SaveUserRequestPolicy(42, UserRequestPolicy{
			ModelRequestPolicy: ModelRequestPolicy{PolicyVersion: version, Model: "version-test"},
			RoutingGroup:       "alpha",
		}))
		assert.Equal(t, before, common.OptionMap)
	}
	assert.Equal(t, dto.ParameterCapabilityActionClamp, GetModelRequestPolicy("version-test").ResolvedCapabilities()["temperature"].OnViolation)
}

func TestParameterPolicyPublicStage(t *testing.T) {
	const modelName = "policy-stage"
	declared := func(p map[string]dto.ParameterCapability) *dto.ParameterCapabilityConfig {
		return &dto.ParameterCapabilityConfig{Defaults: p}
	}
	release := &ParameterPolicyRelease{
		Model: ModelRequestPolicy{PolicyVersion: 2, Model: modelName,
			ParameterCapabilities: declared(map[string]dto.ParameterCapability{
				"temperature": {Min: new(0.0), Max: new(1.0)}, "tools": {Supported: new(false)},
			}),
			ParamOverride: map[string]any{"temperature": 0.5, "top_p": 0.7},
		},
		Users: map[int][]UserRequestPolicy{42: {{
			RoutingGroup: "alpha",
			ModelRequestPolicy: ModelRequestPolicy{PolicyVersion: 2, Model: modelName,
				ParameterCapabilities: declared(map[string]dto.ParameterCapability{"temperature": {Max: new(1.5)}}),
				ParamOverride: map[string]any{"operations": []any{map[string]any{
					"mode": "set", "path": "temperature", "value": 0.8,
					"conditions": []any{map[string]any{"path": "stream", "mode": "full", "value": true}},
				}}},
			},
		}}},
		Channels: map[int]ChannelParameterPolicy{1: {PolicyVersion: 2, UpstreamModel: "vendor",
			ParameterCapabilities: declared(map[string]dto.ParameterCapability{"tools": {Supported: new(true)}}),
			ParamOverride:         map[string]any{"temperature": 1.0},
		}},
	}
	require.NoError(t, release.Validate())
	assert.Nil(t, release.UserPolicy(42, "auto", modelName))
	assert.Nil(t, release.UserPolicy(42, "beta", modelName))
	assert.NotNil(t, release.UserPolicy(42, "alpha", modelName+"@temperature:0.2"))
	p := release.PublicPolicy(42, "alpha", modelName)
	resolved := p.ResolvedCapabilities()
	assert.Equal(t, new(1.5), resolved["temperature"].Max)
	assert.Nil(t, resolved["temperature"].Min)
	assert.Equal(t, new(false), resolved["tools"].Supported)
	in := []byte(`{"temperature":0.1,"stream":false}`)
	out, err := relaycommon.ApplyParamOverrideV2(in, p.ParamOverride, &relaycommon.RelayInfo{OriginModelName: modelName}, false, nil)
	require.NoError(t, err)
	assert.JSONEq(t, `{"temperature":0.1,"stream":false,"top_p":0.7}`, string(out))
	assert.Equal(t, new(0.0), release.PublicPolicy(99, "alpha", modelName).ResolvedCapabilities()["temperature"].Min)
	release.Users[42][0].RoutingGroup = "auto"
	assert.Error(t, release.Validate())
	release.Users[42][0].RoutingGroup = "alpha"
	release.Users[42][0].PolicyVersion = 1
	assert.Error(t, release.Validate())
	release.Users[42][0].PolicyVersion = 2
	release.Model.ParameterCapabilities.Defaults["tools"] = dto.ParameterCapability{ParticipateInSelection: new(false)}
	assert.Error(t, release.Validate())
}

func TestParameterPolicyReleaseDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(filepath.Join(t.TempDir(), "policy.db"))
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN not configured")
				}
				driver = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN not configured")
				}
				driver = postgres.Open(dsn)
			}
			prefix := "ppv2_" + common.GetUUID()[:8] + "_"
			db, err := gorm.Open(driver, &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: prefix}})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			previousDB, previousType, previousSnapshot := DB, common.MainDatabaseType(), requestPolicySnapshot.Load()
			previousActive := activeParameterPolicies.Swap(nil)
			common.OptionMapRWMutex.Lock()
			previousOptions := common.OptionMap
			common.OptionMap = make(map[string]string)
			common.OptionMapRWMutex.Unlock()
			DB = db
			common.SetMainDatabaseType(common.DatabaseType(dialect))
			initCol()
			t.Cleanup(func() {
				assert.NoError(t, db.Migrator().DropTable(&Ability{}, &Channel{}, &User{}, &Option{}))
				common.OptionMapRWMutex.Lock()
				common.OptionMap = previousOptions
				common.OptionMapRWMutex.Unlock()
				requestPolicySnapshot.Store(previousSnapshot)
				activeParameterPolicies.Store(previousActive)
				DB = previousDB
				common.SetMainDatabaseType(previousType)
				initCol()
				assert.NoError(t, sqlDB.Close())
			})
			require.NoError(t, db.AutoMigrate(&Option{}, &User{}, &Channel{}, &Ability{}))
			var version string
			query := "SELECT version()"
			if dialect == "sqlite" {
				query = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(query).Scan(&version).Error)
			t.Logf("database version: %s", version)
			verifyParameterPolicyRelease(t, db)
		})
	}
}

func verifyParameterPolicyRelease(t *testing.T, db *gorm.DB) {
	t.Helper()
	const name = "policy-release"
	const userID = 42
	require.NoError(t, db.Create(&User{Id: userID, Username: "policy-canary"}).Error)
	require.NoError(t, SaveModelRequestPolicy(ModelRequestPolicy{
		Model: name, ParamOverride: map[string]any{"temperature": 0.8}, HeaderOverride: map[string]any{"X-Private": "not-in-release"},
	}))
	require.NoError(t, db.Create(&Option{Key: "UserRequestPolicy.42",
		Value: `[{"model":"other","routing_group":"alpha","future_field":{"enabled":false},"revision":"old"}]`}).Error)
	user := UserRequestPolicy{RoutingGroup: "alpha", ModelRequestPolicy: ModelRequestPolicy{
		Model: name, ParamOverride: map[string]any{"top_p": 0.2},
	}}
	require.NoError(t, SaveUserRequestPolicy(userID, user))
	var saved Option
	require.NoError(t, db.Where(&Option{Key: "UserRequestPolicy.42"}).First(&saved).Error)
	assert.Contains(t, saved.Value, `"future_field":{"enabled":false}`)
	ch := Channel{Key: "private-channel-key", Name: "dual", Models: name + ",other", Group: "alpha,beta",
		ParamOverride: new(`{"temperature":0.4}`), ModelMapping: new(`{"policy-release":"vendor"}`),
		HeaderOverride: new(`{"Authorization":"private-header-value"}`),
	}
	require.NoError(t, db.Create(&ch).Error)
	second := Channel{Key: "second-key", Name: "second", Models: name, Group: "beta",
		Type: constant.ChannelTypeTaskPlugin, Setting: new(`{"task_plugin_key":"fixed-driver"}`)}
	require.NoError(t, db.Create(&second).Error)
	require.NoError(t, db.Create(&[]Ability{
		{ChannelId: ch.Id, Group: "beta", Model: name, Enabled: true},
		{ChannelId: ch.Id, Group: "alpha", Model: name, Enabled: true},
		{ChannelId: second.Id, Group: "beta", Model: name, Enabled: true},
		{ChannelId: ch.Id, Group: "beta", Model: "other", Enabled: true},
	}).Error)
	s, err := InspectParameterPolicySources(name, userID)
	require.NoError(t, err)
	require.Len(t, s.Channels, 2)
	assert.True(t, s.FixedBody[second.Id])
	assert.False(t, s.FixedBody[ch.Id])
	assert.Equal(t, "vendor", s.Channels[ch.Id].UpstreamModel)
	assert.Equal(t, []string{"alpha", "beta"}, s.Groups[ch.Id])
	require.Len(t, s.Users[userID], 1)
	encoded, err := common.Marshal(s)
	require.NoError(t, err)
	for _, private := range []string{"private-channel-key", "private-header-value", "not-in-release"} {
		assert.NotContains(t, string(encoded), private)
	}
	assert.Nil(t, GetParameterPolicyRelease(name, userID))
	prepare := func(s *ParameterPolicySources, value float64) ParameterPolicyRelease {
		t.Helper()
		draft := ParameterPolicyRelease{UserID: s.UserID, SourceDigest: s.SourceDigest,
			Model: ModelRequestPolicy{PolicyVersion: 2, Model: name, ParamOverride: map[string]any{"temperature": value}},
			Users: map[int][]UserRequestPolicy{userID: {s.Users[userID][0]}}, Channels: maps.Clone(s.Channels)}
		draft.Users[userID][0].PolicyVersion = 2
		for id, channel := range draft.Channels {
			channel.PolicyVersion = 2
			draft.Channels[id] = channel
		}
		return draft
	}
	draft := prepare(s, 0.7)
	s.PassThrough[ch.Id] = true
	raw := draft.Channels[ch.Id]
	raw.ParamOverride = nil
	draft.Channels[ch.Id] = raw
	assert.ErrorContains(t, s.ValidateRelease(&draft), "raw pass-through")
	draft.Model.ParamOverride = nil
	assert.ErrorContains(t, s.ValidateRelease(&draft), "raw pass-through", "the user rewrite also requires a writable body")
	s.PassThrough[ch.Id] = false
	draft = prepare(s, 0.7)
	fixed := draft.Channels[second.Id]
	fixed.ParamOverride = map[string]any{"temperature": 0.4}
	draft.Channels[second.Id] = fixed
	_, err = PublishParameterPolicy(draft, "")
	assert.ErrorContains(t, err, "fixed task descriptors")
	delete(draft.Channels, second.Id)
	_, err = PublishParameterPolicy(draft, "")
	assert.ErrorIs(t, err, ErrParameterPolicyConflict)
	draft = prepare(s, 0.7)
	draft.Users[userID][0].Revision = "stale"
	_, err = PublishParameterPolicy(draft, "")
	assert.ErrorIs(t, err, ErrParameterPolicyConflict)
	draft = prepare(s, 0.7)
	user.Revision = s.Users[userID][0].Revision
	user.ParamOverride["top_p"] = 0.6
	require.NoError(t, SaveUserRequestPolicy(userID, user))
	_, err = PublishParameterPolicy(draft, "")
	assert.ErrorIs(t, err, ErrParameterPolicyConflict)
	s, err = InspectParameterPolicySources(name, userID)
	require.NoError(t, err)
	draft = prepare(s, 0.7)
	require.NoError(t, db.Model(&second).Update("model_mapping", `{"policy-release":"different"}`).Error)
	_, err = PublishParameterPolicy(draft, "")
	assert.ErrorIs(t, err, ErrParameterPolicyConflict)
	assert.Nil(t, GetParameterPolicyRelease(name, userID))
	s, err = InspectParameterPolicySources(name, userID)
	require.NoError(t, err)
	draft = prepare(s, 0.7)
	first, err := PublishParameterPolicy(draft, "")
	require.NoError(t, err)
	pinned := GetParameterPolicyRelease(name, userID)
	require.NotNil(t, pinned)
	require.True(t, pinned.SupportOnlyMedia())
	assert.Equal(t, first.Revision, pinned.Revision)
	// Reusing a channel ID for another provider must not reuse the
	// previous provider's V2 rules, even if its model name is unchanged.
	changed := second
	changed.Type = constant.ChannelTypeOpenAI
	filters := ChannelSelectionFilters{ParameterRelease: pinned}
	supported, mismatch := filters.SupportsParameters(&changed, nil, name)
	assert.False(t, supported)
	assert.ErrorContains(t, mismatch, "channel type changed")
	assert.Nil(t, GetParameterPolicyRelease(name, 43))
	assert.Nil(t, GetParameterPolicyRelease("other", userID))
	const modified = name + "@temperature:0.2"
	assert.Equal(t, first.Revision, GetParameterPolicyRelease(modified, userID).Revision)
	require.NoError(t, SaveModelRequestPolicy(ModelRequestPolicy{Model: modified,
		ParameterCapabilities: &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{"tools": {Supported: new(false)}}},
	}))
	assert.Nil(t, GetParameterPolicyRelease(modified, userID), "an exact V1 policy was never reviewed in the base release")
	modifiedSources, err := InspectParameterPolicySources(modified, userID)
	require.NoError(t, err)
	specific := prepare(modifiedSources, 0.9)
	specific.Model.Model = modified
	exact, err := PublishParameterPolicy(specific, "")
	require.NoError(t, err)
	assert.Equal(t, exact.Revision, GetParameterPolicyRelease(modified, userID).Revision)
	_, err = RollbackParameterPolicy(modified, userID, exact.Revision)
	require.NoError(t, err)
	assert.Nil(t, GetParameterPolicyRelease(modified, userID))
	assert.Equal(t, first.Revision, GetParameterPolicyRelease(name, userID).Revision)
	repeated, err := PublishParameterPolicy(draft, "")
	require.NoError(t, err)
	assert.Equal(t, first.Revision, repeated.Revision)
	draft.Model.ParamOverride["temperature"] = 9.0
	assert.Equal(t, 0.7, pinned.Model.ParamOverride["temperature"])
	assert.Equal(t, 0.8, GetModelRequestPolicy(name).ParamOverride["temperature"])
	assert.Equal(t, 0.6, GetUserRequestPolicy(userID, "alpha", name).ParamOverride["top_p"])
	s, err = InspectParameterPolicySources(name, userID)
	require.NoError(t, err)
	assert.Equal(t, first.Revision, s.ActiveRevision)
	for _, key := range []string{parameterPolicyActiveKey(name, userID), parameterPolicyArchivePrefix + first.Revision} {
		assert.Error(t, UpdateOption(key, "{}"))
		assert.Error(t, UpdateOptionsBulk(map[string]string{strings.ToLower(key): "{}"}))
		assert.NotContains(t, common.OptionMap, key)
	}

	// Two distinct drafts with one base revision cannot both succeed.
	var wg sync.WaitGroup
	var revisions [2]*ParameterPolicyRelease
	var errs [2]error
	for i, value := range []float64{0.3, 0.5} {
		candidate := prepare(s, value)
		wg.Go(func() { revisions[i], errs[i] = PublishParameterPolicy(candidate, first.Revision) })
	}
	wg.Wait()
	if errors.Is(errs[0], ErrParameterPolicyConflict) {
		revisions[0], revisions[1] = revisions[1], revisions[0]
		errs[0], errs[1] = errs[1], errs[0]
	}
	require.NoError(t, errs[0])
	assert.ErrorIs(t, errs[1], ErrParameterPolicyConflict)
	winner := revisions[0]
	_, err = RollbackParameterPolicy(name, userID, first.Revision)
	assert.ErrorIs(t, err, ErrParameterPolicyConflict)
	for range 2 {
		loadOptionsFromDatabase()
		current := GetParameterPolicyRelease(name, userID)
		require.NotNil(t, current)
		assert.Equal(t, winner.Revision, current.Revision)
		assert.Equal(t, 0.7, pinned.Model.ParamOverride["temperature"])
	}
	// A replica never accepts a partial or unsupported publication.
	key := parameterPolicyActiveKey(name, userID)
	var row Option
	require.NoError(t, db.Where(&Option{Key: key}).First(&row).Error)
	corrupt := strings.Replace(row.Value, `"policy_version":2`, `"policy_version":3`, 1)
	require.NotEqual(t, row.Value, corrupt)
	require.NoError(t, db.Model(&row).Update("value", corrupt).Error)
	loadOptionsFromDatabase()
	assert.Equal(t, winner.Revision, GetParameterPolicyRelease(name, userID).Revision)
	activeParameterPolicies.Store(nil)
	loadOptionsFromDatabase()
	assert.Equal(t, first.Revision, GetParameterPolicyRelease(name, userID).Revision)
	// A missing intermediate archive does not make an older verified
	// revision unusable on a freshly started node.
	var broken parameterPolicyManifest
	require.NoError(t, common.UnmarshalJsonStr(corrupt, &broken))
	broken.Previous = append(broken.Previous, strings.Repeat("0", 64))
	incomplete, err := common.Marshal(broken)
	require.NoError(t, err)
	require.NoError(t, db.Model(&row).Update("value", string(incomplete)).Error)
	activeParameterPolicies.Store(nil)
	loadOptionsFromDatabase()
	require.NotNil(t, GetParameterPolicyRelease(name, userID))
	assert.Equal(t, first.Revision, GetParameterPolicyRelease(name, userID).Revision)
	require.NoError(t, db.Model(&row).Update("value", strings.Replace(corrupt, `"policy_version":3`, `"policy_version":2`, 1)).Error)
	rev, err := RollbackParameterPolicy(name, userID, winner.Revision)
	require.NoError(t, err)
	assert.Equal(t, first.Revision, rev)
	rev, err = RollbackParameterPolicy(name, userID, rev)
	require.NoError(t, err)
	assert.Empty(t, rev)
	loadOptionsFromDatabase()
	assert.Nil(t, GetParameterPolicyRelease(name, userID))
	restore, err := GetParameterPolicyRevision(winner.Revision)
	require.NoError(t, err)
	assert.Equal(t, winner, restore)
	assert.Equal(t, 0.8, GetModelRequestPolicy(name).ParamOverride["temperature"])
	var untouched Channel
	require.NoError(t, db.First(&untouched, ch.Id).Error)
	assert.Equal(t, ch.ParamOverride, untouched.ParamOverride)
	all, err := InspectParameterPolicySources(name, 0)
	require.NoError(t, err)
	global, err := PublishParameterPolicy(prepare(all, 0.9), "")
	require.NoError(t, err)
	assert.Equal(t, global.Revision, GetParameterPolicyRelease(name, 43).Revision)
	assert.Equal(t, global.Revision, GetParameterPolicyRelease(name, userID).Revision)
	_, err = RollbackParameterPolicy(name, 0, global.Revision)
	require.NoError(t, err)

	// Recreate an already published revision from before media_mode. Its
	// original digest and embedded limits must survive a cold read, a new
	// publication and rollback. A new publication may not reuse that schema.
	legacy := prepare(all, 0.35)
	legacyChannel := legacy.Channels[ch.Id]
	legacyChannel.ParameterCapabilities = &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		"items.*.video_url": {Media: &dto.MediaCapability{Kind: "video", Formats: map[string]dto.MediaFormatCapability{
			"url": {Supported: new(true), MaxMediaBytes: new(int64(512))},
		}}},
	}}
	legacy.Channels[ch.Id] = legacyChannel
	legacy.Revision, err = parameterPolicyRevision(legacy)
	require.NoError(t, err)
	archive, err := common.Marshal(legacy)
	require.NoError(t, err)
	assert.NotContains(t, string(archive), "media_mode")
	require.NoError(t, db.Create(&Option{Key: parameterPolicyArchivePrefix + legacy.Revision, Value: string(archive)}).Error)
	require.NoError(t, (parameterPolicyManifest{Active: &legacy}).save(db, parameterPolicyActiveKey(name, 0)))
	activeParameterPolicies.Store(nil)
	loadOptionsFromDatabase()
	pinned = GetParameterPolicyRelease(name, 0)
	require.NotNil(t, pinned)
	assert.False(t, pinned.SupportOnlyMedia())
	assert.Equal(t, legacy.Revision, pinned.Revision)
	_, err = PublishParameterPolicy(legacy, legacy.Revision)
	require.Error(t, err)
	updated := prepare(all, 0.35)
	updatedChannel := updated.Channels[ch.Id]
	updatedChannel.ParameterCapabilities = &dto.ParameterCapabilityConfig{Defaults: map[string]dto.ParameterCapability{
		dto.ParameterCapabilityVideoInput: {Supported: new(false)},
	}}
	updated.Channels[ch.Id] = updatedChannel
	newRelease, err := PublishParameterPolicy(updated, legacy.Revision)
	require.NoError(t, err)
	require.True(t, newRelease.SupportOnlyMedia())
	activeParameterPolicies.Store(nil)
	loadOptionsFromDatabase()
	assert.True(t, GetParameterPolicyRelease(name, 0).SupportOnlyMedia())
	rev, err = RollbackParameterPolicy(name, 0, newRelease.Revision)
	require.NoError(t, err)
	assert.Equal(t, legacy.Revision, rev)
	restored := GetParameterPolicyRelease(name, 0)
	require.NotNil(t, restored)
	assert.False(t, restored.SupportOnlyMedia())
	assert.Equal(t, legacyChannel.ParameterCapabilities, restored.Channels[ch.Id].ParameterCapabilities)
	assert.False(t, pinned.SupportOnlyMedia(), "in-flight attempts keep the original revision")
}
