package store

import (
	"context"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
)

type Point = model.Point
type SpatialAsset = model.SpatialAsset
type ChannelRef = model.ChannelRef
type ChannelBinding = model.ChannelBinding
type Scenario = model.Scenario
type PipelineStageDef = model.PipelineStageDef
type PipelineDef = model.PipelineDef
type RuleCondition = model.RuleCondition
type AggregateDef = model.AggregateDef
type HavingCondition = model.HavingCondition
type ActionRef = model.ActionRef
type RuleDef = model.RuleDef
type ActionDef = model.ActionDef
type ChannelRecord = model.ChannelRecord
type SubscriberConfig = model.SubscriberConfig
type UserRecord = model.UserRecord
type SystemConfig = model.SystemConfig
type Integration = model.Integration
type Notification = model.Notification
type NotificationListOpts = model.NotificationListOpts

type RuleTrigger = model.RuleTrigger

type Store interface {
	Close() error

	CreateScenario(ctx context.Context, s *Scenario) error
	GetScenario(ctx context.Context, id string) (*Scenario, error)
	ListScenarios(ctx context.Context) ([]*Scenario, error)
	UpdateScenario(ctx context.Context, s *Scenario) error
	DeleteScenario(ctx context.Context, id string) error

	CreateSpatialAsset(ctx context.Context, scenarioID string, a *SpatialAsset) error
	ListSpatialAssets(ctx context.Context, scenarioID string) ([]*SpatialAsset, error)
	GetSpatialAsset(ctx context.Context, scenarioID string, assetID string) (*SpatialAsset, error)
	UpdateSpatialAsset(ctx context.Context, scenarioID string, a *SpatialAsset) error
	DeleteSpatialAsset(ctx context.Context, scenarioID string, assetID string) error

	SaveChannel(ctx context.Context, ch *ChannelRecord) error
	GetChannel(ctx context.Context, id string) (*ChannelRecord, error)
	ListChannels(ctx context.Context) ([]*ChannelRecord, error)
	DeleteChannel(ctx context.Context, id string) error

	// InsertChannel 全量插入，冲突返回 error（仅 CreateChannel 用）
	InsertChannel(ctx context.Context, ch *ChannelRecord) error
	// UpdateChannel 全量更新，调用方须保证字段完整
	UpdateChannel(ctx context.Context, ch *ChannelRecord) error
	// PatchChannelStatus 仅更新 status，避免全字段 upsert 覆盖
	PatchChannelStatus(ctx context.Context, id, status string) error
	// PatchChannelDesiredStatus 仅更新 desired_status
	PatchChannelDesiredStatus(ctx context.Context, id, desired string) error
	// PatchChannelResolution 仅更新 width/height/snapshot_at
	PatchChannelResolution(ctx context.Context, id string, width, height int) error
	// DeleteChannelCascade 事务化级联删除：Scenario bindings / SpatialAsset / Notification 引用
	DeleteChannelCascade(ctx context.Context, id string) error

	SaveRule(ctx context.Context, r *RuleDef) error
	GetRule(ctx context.Context, ruleID string) (*RuleDef, error)
	ListRules(ctx context.Context) ([]*RuleDef, error)
	ListRulesByScenario(ctx context.Context, scenarioID string) ([]*RuleDef, error)
	DeleteRule(ctx context.Context, ruleID string) error
	AssociateRuleWithScenario(ctx context.Context, ruleID string, scenarioID string) error
	DissociateRuleFromScenario(ctx context.Context, ruleID string, scenarioID string) error
	ListRuleScenarios(ctx context.Context, ruleID string) ([]string, error)
	ListScenarioRuleIDs(ctx context.Context, scenarioID string) ([]string, error)

	SaveAction(ctx context.Context, a *ActionDef) error
	GetAction(ctx context.Context, actionID string) (*ActionDef, error)
	ListActions(ctx context.Context) ([]*ActionDef, error)
	ListActionsByScenario(ctx context.Context, scenarioID string) ([]*ActionDef, error)
	DeleteAction(ctx context.Context, actionID string) error
	AssociateActionWithScenario(ctx context.Context, actionID string, scenarioID string) error
	DissociateActionFromScenario(ctx context.Context, actionID string, scenarioID string) error
	ListActionScenarios(ctx context.Context, actionID string) ([]string, error)
	ListScenarioActionIDs(ctx context.Context, scenarioID string) ([]string, error)

	CreateSubscriber(ctx context.Context, s *SubscriberConfig) error
	GetSubscriber(ctx context.Context, id string) (*SubscriberConfig, error)
	ListSubscribers(ctx context.Context) ([]*SubscriberConfig, error)
	UpdateSubscriber(ctx context.Context, s *SubscriberConfig) error
	DeleteSubscriber(ctx context.Context, id string) error

	SaveModel(ctx context.Context, m *model.ModelRecord) error
	GetModel(ctx context.Context, id string) (*model.ModelRecord, error)
	UpdateModel(ctx context.Context, m *model.ModelRecord) error
	PatchModelEnabled(ctx context.Context, id string, enabled bool) error
	ListModels(ctx context.Context) ([]*model.ModelRecord, error)
	DeleteModel(ctx context.Context, id string) error

	GetAIGlobalConfig(ctx context.Context, key string) (string, error)
	SaveAIGlobalConfig(ctx context.Context, key, value string) error

	SaveProfile(ctx context.Context, p *model.ProfileRecord) error
	GetProfile(ctx context.Context, name string) (*model.ProfileRecord, error)
	UpdateProfile(ctx context.Context, p *model.ProfileRecord) error
	ListProfiles(ctx context.Context) ([]*model.ProfileRecord, error)
	DeleteProfile(ctx context.Context, name string) error

	SaveUser(ctx context.Context, u *UserRecord) error
	GetUser(ctx context.Context, id string) (*UserRecord, error)
	GetUserByUsername(ctx context.Context, username string) (*UserRecord, error)
	UpdateUser(ctx context.Context, u *UserRecord) error
	ListUsers(ctx context.Context) ([]*UserRecord, error)
	DeleteUser(ctx context.Context, id string) error
	PatchUserLastLogin(ctx context.Context, id string) error

	SaveSystemConfig(ctx context.Context, c *SystemConfig) error
	GetSystemConfig(ctx context.Context, category, key string) (*SystemConfig, error)
	ListSystemConfigs(ctx context.Context, category string) ([]*SystemConfig, error)
	ListSystemConfigCategories(ctx context.Context) ([]string, error)
	DeleteSystemConfig(ctx context.Context, category, key string) error
	BatchSaveSystemConfigs(ctx context.Context, configs []*SystemConfig) error

	CreateIntegration(ctx context.Context, i *Integration) error
	GetIntegration(ctx context.Context, id string) (*Integration, error)
	ListIntegrations(ctx context.Context) ([]*Integration, error)
	ListIntegrationsByType(ctx context.Context, intType string) ([]*Integration, error)
	UpdateIntegration(ctx context.Context, i *Integration) error
	PatchIntegrationStatus(ctx context.Context, id, status string) error
	DeleteIntegration(ctx context.Context, id string) error

	// ScenePackage 场景包管理
	SaveScenePackage(ctx context.Context, pkg *model.ScenePackageRecord) error
	GetScenePackage(ctx context.Context, id string) (*model.ScenePackageRecord, error)
	GetScenePackageByPkgID(ctx context.Context, pkgID, version string) (*model.ScenePackageRecord, error)
	ListScenePackages(ctx context.Context) ([]*model.ScenePackageRecord, error)
	ListScenePackageVersions(ctx context.Context, pkgID string) ([]*model.ScenePackageRecord, error)
	PatchScenePackageStatus(ctx context.Context, id string, status string) error
	DeleteScenePackage(ctx context.Context, id string) error

	// Notification 通知管理
	CreateNotification(ctx context.Context, n *Notification) error
	GetNotification(ctx context.Context, id string) (*Notification, error)
	ListNotifications(ctx context.Context, opts NotificationListOpts) ([]*Notification, int, error)
	AcknowledgeNotification(ctx context.Context, id string) error
	AcknowledgeAllNotifications(ctx context.Context) error
	DeleteNotification(ctx context.Context, id string) error
	CleanupOldNotifications(ctx context.Context, maxAge time.Duration) (int, error)
	GetUnreadNotificationCount(ctx context.Context) (int, error)
}
