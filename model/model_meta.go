package model

import (
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

const (
	NameRuleExact = iota
	NameRulePrefix
	NameRuleContains
	NameRuleSuffix
)

type ModelSquareState string

const (
	ModelSquareVisible     ModelSquareState = "visible"
	ModelSquareUnavailable ModelSquareState = "unavailable"
	ModelSquareHidden      ModelSquareState = "hidden"
	ModelSquarePartial     ModelSquareState = "partial"
)

type BoundChannel struct {
	Name string `json:"name"`
	Type int    `json:"type"`
}

type Model struct {
	Id          int    `json:"id"`
	ModelName   string `json:"model_name" gorm:"size:128;not null;uniqueIndex:uk_model_name_delete_at,priority:1"`
	Description string `json:"description,omitempty" gorm:"type:text"`
	Icon        string `json:"icon,omitempty" gorm:"type:varchar(128)"`
	Tags        string `json:"tags,omitempty" gorm:"type:varchar(255)"`
	VendorID    int    `json:"vendor_id,omitempty" gorm:"index"`
	Endpoints   string `json:"endpoints,omitempty" gorm:"type:text"`
	// ModelInfo 是管理员为模型配置的自定义元数据，仅通过模型信息接口返回，
	// 不会合并进转发给上游的请求体。
	ModelInfo          JSONObject     `json:"model_info" gorm:"type:text"`
	SupportedEndpoints []string       `json:"supported_endpoints,omitempty" gorm:"-"`
	Status             int            `json:"status" gorm:"default:1"`
	SyncOfficial       int            `json:"sync_official" gorm:"default:1"`
	CreatedTime        int64          `json:"created_time" gorm:"bigint"`
	UpdatedTime        int64          `json:"updated_time" gorm:"bigint"`
	DeletedAt          gorm.DeletedAt `json:"-" gorm:"index;uniqueIndex:uk_model_name_delete_at,priority:2"`
	// ResourceScope 描述模型元数据的归属：公共、组织、团队或项目。
	ResourceScope

	BoundChannels []BoundChannel `json:"bound_channels,omitempty" gorm:"-"`
	EnableGroups  []string       `json:"enable_groups,omitempty" gorm:"-"`
	QuotaTypes    []int          `json:"quota_types,omitempty" gorm:"-"`
	NameRule      int            `json:"name_rule" gorm:"default:0"`

	MatchedModels []string `json:"matched_models,omitempty" gorm:"-"`
	MatchedCount  int      `json:"matched_count,omitempty" gorm:"-"`

	HasMetadata            bool             `json:"has_metadata" gorm:"-"`
	ConfiguredChannelCount int              `json:"configured_channel_count" gorm:"-"`
	SquareState            ModelSquareState `json:"square_state" gorm:"-"`
}

// MatchesName applies a metadata rule to a concrete channel model name.
func (mi *Model) MatchesName(name string) bool {
	switch mi.NameRule {
	case NameRulePrefix:
		return strings.HasPrefix(name, mi.ModelName)
	case NameRuleSuffix:
		return strings.HasSuffix(name, mi.ModelName)
	case NameRuleContains:
		return strings.Contains(name, mi.ModelName)
	default:
		return name == mi.ModelName
	}
}

// resolveModelMetadata preserves catalog precedence: exact, prefix, suffix,
// then contains. The first matching record within a rule type wins.
func resolveModelMetadata(records []Model, names []string) map[string]*Model {
	resolved := make(map[string]*Model)
	for i := range records {
		if records[i].NameRule == NameRuleExact {
			resolved[records[i].ModelName] = &records[i]
		}
	}
	for _, rule := range []int{NameRulePrefix, NameRuleSuffix, NameRuleContains} {
		for i := range records {
			metadata := &records[i]
			if metadata.NameRule != rule {
				continue
			}
			for _, name := range names {
				if _, exists := resolved[name]; !exists && metadata.MatchesName(name) {
					resolved[name] = metadata
				}
			}
		}
	}
	return resolved
}

// metadataScopeKey 标识一个资源归属范围。
type metadataScopeKey struct {
	scope   string
	ownerId int
}

func metadataScopeKeyOf(scope string, ownerId int) metadataScopeKey {
	normalized, id := ResourceScope{OwnerScope: scope, OwnerId: ownerId}.NormalizeResourceScope()
	return metadataScopeKey{scope: normalized, ownerId: id}
}

// modelVisibility 描述成员在模型管理列表中可见的公共模型范围。
// restricted 为 true 时仅 allowed 中的公共模型可见；空白名单表示不限制，
// 默认全部公共模型分配给该范围。租户自有的同名记录与公共记录并存展示。
type modelVisibility struct {
	restricted bool
	allowed    map[string]bool
}

func (v *modelVisibility) needsFiltering() bool {
	return v != nil && v.restricted
}

// allowsCatalogName 判断渠道中配置的模型名是否可以作为目录行展示。
func (v *modelVisibility) allowsCatalogName(name string) bool {
	if v == nil || !v.restricted {
		return true
	}
	return v.allowed[name]
}

// allowsRecord 判断一条模型元数据记录是否属于当前成员的可见模型范围。
// 租户自有记录始终可见；公共记录需要满足白名单。
func (v *modelVisibility) allowsRecord(record *Model) bool {
	if record == nil || !record.IsPublicResourceScope() {
		return true
	}
	if record.NameRule == NameRuleExact {
		if v != nil && v.restricted && !v.allowed[record.ModelName] {
			return false
		}
		return true
	}
	if v == nil || !v.restricted {
		return true
	}
	for name := range v.allowed {
		if record.MatchesName(name) {
			return true
		}
	}
	return false
}

// loadModelVisibility 按管理范围及其父链的组织/团队/项目模型白名单计算公共模型
// 可见范围，语义与运行时 EffectiveModelLimits 一致：空列表跳过、非空列表逐个取
// 交集、父链全部为空表示不限制。多个管理实体分别计算，任一实体不受限则整体不
// 受限，否则取各实体允许集合的并集。
func loadModelVisibility(membership *TenantScopeMembership) (*modelVisibility, error) {
	visibility := &modelVisibility{}
	if membership == nil || membership.All {
		return visibility, nil
	}
	if len(membership.ManagedOrganizationIds) == 0 && len(membership.ManagedTeamIds) == 0 && len(membership.ManagedProjectIds) == 0 {
		return visibility, nil
	}

	projectWhitelists := make(map[int]StringList, len(membership.ManagedProjectIds))
	teamWhitelists := make(map[int]StringList, len(membership.ManagedTeamIds))
	orgWhitelists := make(map[int]StringList, len(membership.ManagedOrganizationIds))
	projectTeamIDs := make(map[int]int, len(membership.ManagedProjectIds))
	teamOrgIDs := make(map[int]int, len(membership.ManagedTeamIds))

	teamIDs := append([]int(nil), membership.ManagedTeamIds...)
	if len(membership.ManagedProjectIds) > 0 {
		var projects []Project
		if err := DB.Select("id", "team_id", "models").
			Where("id IN ?", membership.ManagedProjectIds).Find(&projects).Error; err != nil {
			return nil, err
		}
		for _, project := range projects {
			projectWhitelists[project.Id] = project.Models
			projectTeamIDs[project.Id] = project.TeamId
			if project.TeamId > 0 {
				teamIDs = append(teamIDs, project.TeamId)
			}
		}
	}
	teamIDs = sortUniqueIds(teamIDs)

	orgIDs := append([]int(nil), membership.ManagedOrganizationIds...)
	if len(teamIDs) > 0 {
		var teams []Team
		if err := DB.Select("id", "organization_id", "models").
			Where("id IN ?", teamIDs).Find(&teams).Error; err != nil {
			return nil, err
		}
		for _, team := range teams {
			teamWhitelists[team.Id] = team.Models
			teamOrgIDs[team.Id] = team.OrganizationId
			if team.OrganizationId > 0 {
				orgIDs = append(orgIDs, team.OrganizationId)
			}
		}
	}
	orgIDs = sortUniqueIds(orgIDs)
	if len(orgIDs) > 0 {
		var organizations []Organization
		if err := DB.Select("id", "models").
			Where("id IN ?", orgIDs).Find(&organizations).Error; err != nil {
			return nil, err
		}
		for _, organization := range organizations {
			orgWhitelists[organization.Id] = organization.Models
		}
	}

	chains := make([][]StringList, 0, len(membership.ManagedOrganizationIds)+len(membership.ManagedTeamIds)+len(membership.ManagedProjectIds))
	for _, orgID := range membership.ManagedOrganizationIds {
		chains = append(chains, []StringList{orgWhitelists[orgID]})
	}
	for _, teamID := range membership.ManagedTeamIds {
		chains = append(chains, []StringList{
			orgWhitelists[teamOrgIDs[teamID]],
			teamWhitelists[teamID],
		})
	}
	for _, projectID := range membership.ManagedProjectIds {
		teamID := projectTeamIDs[projectID]
		chains = append(chains, []StringList{
			orgWhitelists[teamOrgIDs[teamID]],
			teamWhitelists[teamID],
			projectWhitelists[projectID],
		})
	}

	allowed := make(map[string]bool)
	for _, chain := range chains {
		limit, limited := intersectModelWhitelist(chain)
		if !limited {
			// 任一管理实体的父链未配置白名单时，按约定默认允许所有公共模型。
			visibility.restricted = false
			return visibility, nil
		}
		for name := range limit {
			allowed[name] = true
		}
	}
	visibility.restricted = len(chains) > 0
	if visibility.restricted {
		visibility.allowed = allowed
	}
	return visibility, nil
}

// intersectModelWhitelist 按运行时语义合并归属链上的模型白名单：空列表跳过，
// 非空列表依次取交集；limited 为 false 表示整条链未限制模型。
func intersectModelWhitelist(chain []StringList) (map[string]bool, bool) {
	var limit map[string]bool
	for _, list := range chain {
		if len(list) == 0 {
			continue
		}
		allowed := make(map[string]bool, len(list))
		for _, raw := range list {
			if name := strings.TrimSpace(raw); name != "" {
				allowed[name] = true
			}
		}
		if limit == nil {
			limit = allowed
			continue
		}
		for name := range limit {
			if !allowed[name] {
				delete(limit, name)
			}
		}
	}
	return limit, limit != nil
}

// ResolveModelMetadataForNames 加载公共归属的模型元数据规则，并解析每个模型名适用的记录。
func ResolveModelMetadataForNames(names []string) (map[string]*Model, error) {
	if len(names) == 0 {
		return map[string]*Model{}, nil
	}
	var records []Model
	if err := ApplyPublicResourceScope(DB.Model(&Model{})).Find(&records).Error; err != nil {
		return nil, err
	}
	return resolveModelMetadata(records, names), nil
}

// ModelMetadataLayers 按归属层级保存解析出的模型元数据记录，层级由低到高为
// 公共、组织、团队、项目。
type ModelMetadataLayers struct {
	Public       map[string]*Model
	Organization map[string]*Model
	Team         map[string]*Model
	Project      map[string]*Model
}

// Resolve 返回对具体模型名生效的最高层记录。
func (l *ModelMetadataLayers) Resolve(name string) *Model {
	if l == nil {
		return nil
	}
	if record := l.Project[name]; record != nil {
		return record
	}
	if record := l.Team[name]; record != nil {
		return record
	}
	if record := l.Organization[name]; record != nil {
		return record
	}
	return l.Public[name]
}

// ResolveModelMetadataLayersForNamesWithTenant 分层解析公共、组织、团队、项目的
// 模型元数据记录；同一层内按 exact、prefix、suffix、contains 规则匹配。
func ResolveModelMetadataLayersForNamesWithTenant(names []string, tenant *TenantContext) (*ModelMetadataLayers, error) {
	layers := &ModelMetadataLayers{
		Public:       map[string]*Model{},
		Organization: map[string]*Model{},
		Team:         map[string]*Model{},
		Project:      map[string]*Model{},
	}
	if len(names) == 0 {
		return layers, nil
	}
	var records []Model
	if err := ApplyPublicResourceScope(DB.Model(&Model{})).Find(&records).Error; err != nil {
		return nil, err
	}
	layers.Public = resolveModelMetadata(records, names)
	if tenant == nil {
		return layers, nil
	}
	organizationId := tenant.OrganizationIdOf()
	if organizationId == 0 && tenant.Organization != nil {
		organizationId = tenant.Organization.Id
	}
	teamId := tenant.TeamIdOf()
	if teamId == 0 && tenant.Team != nil {
		teamId = tenant.Team.Id
	}
	projectId := tenant.ProjectIdOf()
	if projectId == 0 && tenant.Project != nil {
		projectId = tenant.Project.Id
	}
	tenantLayers := []struct {
		scope   string
		ownerId int
		target  *map[string]*Model
	}{
		{ResourceScopeOrganization, organizationId, &layers.Organization},
		{ResourceScopeTeam, teamId, &layers.Team},
		{ResourceScopeProject, projectId, &layers.Project},
	}
	for _, layer := range tenantLayers {
		if layer.ownerId <= 0 {
			continue
		}
		var layerRecords []Model
		if err := DB.Where("owner_scope = ? AND owner_id = ?", layer.scope, layer.ownerId).Find(&layerRecords).Error; err != nil {
			return nil, err
		}
		*layer.target = resolveModelMetadata(layerRecords, names)
	}
	return layers, nil
}

// ResolveModelMetadataForNamesWithTenant 按公共、组织、团队、项目由低到高的优先级解析
// 模型元数据，租户归属记录覆盖公共归属记录；未指定租户时仅使用公共归属。
func ResolveModelMetadataForNamesWithTenant(names []string, tenant *TenantContext) (map[string]*Model, error) {
	layers, err := ResolveModelMetadataLayersForNamesWithTenant(names, tenant)
	if err != nil {
		return nil, err
	}
	resolved := make(map[string]*Model, len(names))
	for _, layer := range []map[string]*Model{layers.Public, layers.Organization, layers.Team, layers.Project} {
		for name, record := range layer {
			resolved[name] = record
		}
	}
	return resolved, nil
}

// ModelChannelScopes 按模型行的归属链判断渠道是否可以服务该行，语义与运行时
// FilterTenantScope 一致：公共渠道对所有归属开放，租户渠道只匹配所属组织、
// 团队或项目链上的实体。
type ModelChannelScopes struct {
	chains map[metadataScopeKey]modelScopeChain
}

type modelScopeChain struct {
	orgId     int
	teamId    int
	projectId int
}

func (c modelScopeChain) allows(channel ResourceScope) bool {
	scope, ownerId := channel.NormalizeResourceScope()
	switch scope {
	case ResourceScopePublic:
		return true
	case ResourceScopeOrganization:
		return ownerId > 0 && ownerId == c.orgId
	case ResourceScopeTeam:
		return ownerId > 0 && ownerId == c.teamId
	case ResourceScopeProject:
		return ownerId > 0 && ownerId == c.projectId
	default:
		return false
	}
}

func (s *ModelChannelScopes) allowsScope(scopeKey metadataScopeKey, channel ResourceScope) bool {
	if s == nil {
		return true
	}
	// 未解析到归属链的行按公共范围处理，避免公共行把租户渠道计入统计。
	return s.chains[scopeKey].allows(channel)
}

// AllowsRow 判断渠道是否可以服务指定模型行。
func (s *ModelChannelScopes) AllowsRow(row *Model, channel ResourceScope) bool {
	if row == nil {
		return false
	}
	return s.allowsScope(metadataScopeKeyOf(row.OwnerScope, row.OwnerId), channel)
}

// ResolveModelChannelScopes 批量解析模型行的归属父链（项目→团队→组织）。
func ResolveModelChannelScopes(rows []*Model) (*ModelChannelScopes, error) {
	scopes := &ModelChannelScopes{chains: make(map[metadataScopeKey]modelScopeChain, len(rows))}
	projectIDs := make(map[int]struct{})
	teamIDs := make(map[int]struct{})
	for _, row := range rows {
		if row == nil {
			continue
		}
		scope, ownerId := row.NormalizeResourceScope()
		if ownerId <= 0 {
			continue
		}
		switch scope {
		case ResourceScopeTeam:
			teamIDs[ownerId] = struct{}{}
		case ResourceScopeProject:
			projectIDs[ownerId] = struct{}{}
		}
	}
	projectTeamIDs := make(map[int]int, len(projectIDs))
	if len(projectIDs) > 0 {
		ids := make([]int, 0, len(projectIDs))
		for id := range projectIDs {
			ids = append(ids, id)
		}
		var projects []Project
		if err := DB.Select("id", "team_id").Where("id IN ?", ids).Find(&projects).Error; err != nil {
			return nil, err
		}
		for _, project := range projects {
			projectTeamIDs[project.Id] = project.TeamId
			if project.TeamId > 0 {
				teamIDs[project.TeamId] = struct{}{}
			}
		}
	}
	teamOrgIDs := make(map[int]int, len(teamIDs))
	if len(teamIDs) > 0 {
		ids := make([]int, 0, len(teamIDs))
		for id := range teamIDs {
			ids = append(ids, id)
		}
		var teams []Team
		if err := DB.Select("id", "organization_id").Where("id IN ?", ids).Find(&teams).Error; err != nil {
			return nil, err
		}
		for _, team := range teams {
			teamOrgIDs[team.Id] = team.OrganizationId
		}
	}
	for _, row := range rows {
		if row == nil {
			continue
		}
		scope, ownerId := row.NormalizeResourceScope()
		chain := modelScopeChain{}
		if ownerId > 0 {
			switch scope {
			case ResourceScopeOrganization:
				chain.orgId = ownerId
			case ResourceScopeTeam:
				chain.teamId = ownerId
				chain.orgId = teamOrgIDs[ownerId]
			case ResourceScopeProject:
				chain.projectId = ownerId
				chain.teamId = projectTeamIDs[ownerId]
				chain.orgId = teamOrgIDs[chain.teamId]
			}
		}
		scopes.chains[metadataScopeKeyOf(scope, ownerId)] = chain
	}
	return scopes, nil
}

// FillModelSquareStates applies the same metadata policy as the public catalog
// to live routes, then aggregates concrete models for metadata rule rows.
func FillModelSquareStates(membership *TenantScopeMembership, rows []*Model, configured map[string][]ConfiguredModelChannel, connections []ModelConnection, scopes *ModelChannelScopes) error {
	if scopes == nil {
		var err error
		scopes, err = ResolveModelChannelScopes(rows)
		if err != nil {
			return err
		}
	}
	visibility, err := loadModelVisibility(membership)
	if err != nil {
		return err
	}
	var metadata []Model
	if err := membership.ApplyManagedScope(DB.Model(&Model{})).Find(&metadata).Error; err != nil {
		return err
	}
	if visibility.needsFiltering() {
		visibleMetadata := make([]Model, 0, len(metadata))
		for i := range metadata {
			if visibility.allowsRecord(&metadata[i]) {
				visibleMetadata = append(visibleMetadata, metadata[i])
			}
		}
		metadata = visibleMetadata
	}
	nameSet := make(map[string]struct{}, len(configured))
	for name := range configured {
		nameSet[name] = struct{}{}
	}
	for _, row := range rows {
		if row != nil && row.NameRule == NameRuleExact {
			nameSet[row.ModelName] = struct{}{}
		}
	}
	names := make([]string, 0, len(nameSet))
	for name := range nameSet {
		names = append(names, name)
	}
	// 按归属范围分层解析元数据，公共层作为保底，租户层覆盖公共层。
	layers := make(map[metadataScopeKey][]Model)
	for _, record := range metadata {
		key := metadataScopeKeyOf(record.OwnerScope, record.OwnerId)
		layers[key] = append(layers[key], record)
	}
	resolvedByScope := make(map[metadataScopeKey]map[string]*Model, len(layers))
	for key, records := range layers {
		resolvedByScope[key] = resolveModelMetadata(records, names)
	}
	publicKey := metadataScopeKeyOf(ResourceScopePublic, 0)
	publicResolved := resolvedByScope[publicKey]
	// 路由可用性按行的归属链判定：公共行只认公共渠道，租户行认父链上的渠道。
	connectionScopes := make(map[string][]ResourceScope)
	for _, connection := range connections {
		connectionScopes[connection.Model] = append(connectionScopes[connection.Model], connection.ResourceScope)
	}
	stateFor := func(scopeKey metadataScopeKey, name string) ModelSquareState {
		policy := publicResolved[name]
		if scopeKey != publicKey {
			// 租户归属行只应用本归属层的元数据策略，公共层的隐藏策略不影响租户自有渠道模型。
			policy = resolvedByScope[scopeKey][name]
		}
		if policy != nil && policy.Status != 1 {
			return ModelSquareHidden
		}
		for _, channelScope := range connectionScopes[name] {
			if scopes.allowsScope(scopeKey, channelScope) {
				return ModelSquareVisible
			}
		}
		return ModelSquareUnavailable
	}
	for _, row := range rows {
		if row == nil {
			continue
		}
		scopeKey := metadataScopeKeyOf(row.OwnerScope, row.OwnerId)
		if row.NameRule == NameRuleExact {
			row.SquareState = stateFor(scopeKey, row.ModelName)
			continue
		}
		total, visible, hidden := 0, 0, 0
		for name, channels := range configured {
			if !row.MatchesName(name) {
				continue
			}
			if !slices.ContainsFunc(channels, func(channel ConfiguredModelChannel) bool {
				return scopes.allowsScope(scopeKey, channel.ResourceScope)
			}) {
				continue
			}
			total++
			switch stateFor(scopeKey, name) {
			case ModelSquareVisible:
				visible++
			case ModelSquareHidden:
				hidden++
			}
		}
		row.SquareState = ModelSquareUnavailable
		switch {
		case total == 0:
			if row.Status != 1 {
				row.SquareState = ModelSquareHidden
			}
		case hidden == total:
			row.SquareState = ModelSquareHidden
		case visible == total:
			row.SquareState = ModelSquareVisible
		case visible > 0:
			row.SquareState = ModelSquarePartial
		}
	}
	return nil
}

// ConfiguredModelChannel 记录配置了某个模型名的渠道及其归属范围。
type ConfiguredModelChannel struct {
	ChannelId int
	ResourceScope
}

// GetConfiguredModelChannels includes disabled channels and reads no credentials.
func GetConfiguredModelChannels(membership *TenantScopeMembership) (map[string][]ConfiguredModelChannel, error) {
	var channels []Channel
	if err := membership.ApplyManagedScope(DB.Select("id", "models", "owner_scope", "owner_id")).Find(&channels).Error; err != nil {
		return nil, err
	}
	configured := make(map[string][]ConfiguredModelChannel)
	for _, channel := range channels {
		scope, ownerId := channel.NormalizeResourceScope()
		channelScope := ResourceScope{OwnerScope: scope, OwnerId: ownerId}
		for _, name := range normalizeLookupValues(channel.GetModels()) {
			configured[name] = append(configured[name], ConfiguredModelChannel{ChannelId: channel.Id, ResourceScope: channelScope})
		}
	}
	return configured, nil
}

// SearchModelsWithChannels augments metadata with concrete configured names.
// Synthetic rows never persist and never affect the public pricing catalog.
func SearchModelsWithChannels(membership *TenantScopeMembership, keyword, vendor, status, syncOfficial string, offset, limit int) ([]*Model, int64, error) {
	visibility, err := loadModelVisibility(membership)
	if err != nil {
		return nil, 0, err
	}
	records, _, err := searchModels(membership, visibility, keyword, vendor, status, syncOfficial, 0, -1)
	if err != nil {
		return nil, 0, err
	}
	_, filterStatus := parseModelStatusFilter(status)
	_, filterSync := parseModelSyncFilter(syncOfficial)
	if !filterStatus && !filterSync && (vendor == "" || vendor == "0") {
		configured, err := GetConfiguredModelChannels(membership)
		if err != nil {
			return nil, 0, err
		}
		var exactRecords []Model
		if err := membership.ApplyManagedScope(DB.Model(&Model{})).
			Select("model_name", "owner_scope", "owner_id").
			Where("name_rule = ?", NameRuleExact).
			Find(&exactRecords).Error; err != nil {
			return nil, 0, err
		}
		// 同名模型在不同归属范围并存，仅跳过同归属已存在精确元数据记录的合成行。
		existing := make(map[metadataScopeKey]map[string]struct{}, len(exactRecords))
		for i := range exactRecords {
			key := metadataScopeKeyOf(exactRecords[i].OwnerScope, exactRecords[i].OwnerId)
			if existing[key] == nil {
				existing[key] = make(map[string]struct{})
			}
			existing[key][exactRecords[i].ModelName] = struct{}{}
		}
		publicKey := metadataScopeKeyOf(ResourceScopePublic, 0)
		type syntheticModel struct {
			name  string
			scope metadataScopeKey
		}
		seen := make(map[syntheticModel]struct{})
		synthetic := make([]syntheticModel, 0)
		for name, channels := range configured {
			if keyword != "" && !strings.Contains(strings.ToLower(name), strings.ToLower(keyword)) {
				continue
			}
			for _, channel := range channels {
				scopeKey := metadataScopeKeyOf(channel.OwnerScope, channel.OwnerId)
				if _, exists := existing[scopeKey][name]; exists {
					continue
				}
				// 公共渠道中的模型仍受公共模型分配白名单限制，租户自有渠道的模型由对应管理者自行管理。
				if scopeKey == publicKey && !visibility.allowsCatalogName(name) {
					continue
				}
				item := syntheticModel{name: name, scope: scopeKey}
				if _, exists := seen[item]; exists {
					continue
				}
				seen[item] = struct{}{}
				synthetic = append(synthetic, item)
			}
		}
		scopeOrder := func(scope string) int {
			switch scope {
			case ResourceScopeOrganization:
				return 1
			case ResourceScopeTeam:
				return 2
			case ResourceScopeProject:
				return 3
			default:
				return 0
			}
		}
		sort.Slice(synthetic, func(i, j int) bool {
			if synthetic[i].name != synthetic[j].name {
				return synthetic[i].name < synthetic[j].name
			}
			left, right := scopeOrder(synthetic[i].scope.scope), scopeOrder(synthetic[j].scope.scope)
			if left != right {
				return left < right
			}
			return synthetic[i].scope.ownerId < synthetic[j].scope.ownerId
		})
		for _, item := range synthetic {
			row := &Model{ModelName: item.name, NameRule: NameRuleExact}
			row.OwnerScope, row.OwnerId = item.scope.scope, item.scope.ownerId
			records = append(records, row)
		}
	}
	total := len(records)
	if offset < 0 {
		offset = 0
	}
	if offset >= total {
		return []*Model{}, int64(total), nil
	}
	end := total
	if limit >= 0 && limit < total-offset {
		end = offset + limit
	}
	return records[offset:end], int64(total), nil
}

func (mi *Model) Insert() error {
	return metadataTransaction(func(tx *gorm.DB) error {
		return insertModelMetadata(tx, mi)
	})
}

func insertModelMetadata(tx *gorm.DB, mi *Model) error {
	if err := validateModelVendor(tx, mi.VendorID); err != nil {
		return err
	}
	now := common.GetTimestamp()
	mi.CreatedTime, mi.UpdatedTime = now, now
	// 归属归一化：空归属视为公共，公共归属的拥有者 ID 固定为 0。
	mi.OwnerScope, mi.OwnerId = mi.NormalizeResourceScope()
	status, syncOfficial := mi.Status, mi.SyncOfficial
	if err := tx.Create(mi).Error; err != nil {
		return err
	}
	mi.Status, mi.SyncOfficial = status, syncOfficial
	return tx.Model(&Model{}).Where("id = ?", mi.Id).Updates(map[string]any{"status": status, "sync_official": syncOfficial}).Error
}

// IsModelNameDuplicated 在指定归属范围内检查模型名是否重复；不同归属允许同名配置。
func IsModelNameDuplicated(id int, name string, ownerScope string, ownerId int) (bool, error) {
	if name == "" {
		return false, nil
	}
	scope, scopeId := ResourceScope{OwnerScope: ownerScope, OwnerId: ownerId}.NormalizeResourceScope()
	db := DB.Model(&Model{}).Where("model_name = ? AND id <> ?", name, id)
	if scope == ResourceScopePublic {
		db = ApplyPublicResourceScope(db)
	} else {
		db = db.Where("owner_scope = ? AND owner_id = ?", scope, scopeId)
	}
	var cnt int64
	err := db.Count(&cnt).Error
	return cnt > 0, err
}

func (mi *Model) Update() error {
	return metadataTransaction(func(tx *gorm.DB) error {
		return updateModelMetadata(tx, mi)
	})
}

func updateModelMetadata(tx *gorm.DB, mi *Model) error {
	if err := validateModelVendor(tx, mi.VendorID); err != nil {
		return err
	}
	mi.UpdatedTime = common.GetTimestamp()
	mi.OwnerScope, mi.OwnerId = mi.NormalizeResourceScope()
	if err := tx.Model(&Model{}).Where("id = ?", mi.Id).
		Select("model_name", "description", "icon", "tags", "vendor_id", "endpoints", "model_info", "status", "sync_official", "name_rule", "updated_time").Updates(mi).Error; err != nil {
		return err
	}
	// Updates 会忽略零值，切换到公共归属时 owner_id 为 0，需要显式写入归属字段。
	return tx.Model(&Model{}).Where("id = ?", mi.Id).
		UpdateColumns(map[string]any{"owner_scope": mi.OwnerScope, "owner_id": mi.OwnerId}).Error
}

func (mi *Model) Delete() error {
	_, err := DeleteModelMetadata(nil, []int{mi.Id}, false, false)
	return err
}

type ModelDeleteResult struct {
	DeletedCount    int `json:"deleted_count"`
	UpdatedChannels int `json:"updated_channels"`
}

// DeleteModelMetadata 删除模型元数据；用户只能删除自己可管理归属的记录（全局管理员管理
// 公共与组织归属，团队、项目归属由组织内部管理者管理），且移除渠道模型名时只影响自己可管理的渠道。
// 渠道移除要求模型为精确匹配记录；移除定价时按名称清理：公共记录清理公共定价（由控制器限制为超级管理员），
// 租户记录只清理对应组织/团队/项目自身的定价覆盖。
func DeleteModelMetadata(membership *TenantScopeMembership, ids []int, removeFromChannels, removePricing bool) (ModelDeleteResult, error) {
	result := ModelDeleteResult{}
	if len(ids) == 0 || len(ids) > 1000 {
		return result, errors.New("select between 1 and 1000 models")
	}
	selected := make(map[int]struct{}, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return result, errors.New("invalid model ID")
		}
		selected[id] = struct{}{}
	}
	modelIDs := make([]int, 0, len(selected))
	for id := range selected {
		modelIDs = append(modelIDs, id)
	}
	sort.Ints(modelIDs)
	names := make(map[string]struct{}, len(modelIDs))
	globalNames := make(map[string]struct{}, len(modelIDs))
	type tenantPricingKey struct {
		scope   string
		ownerId int
	}
	tenantNames := make(map[tenantPricingKey]map[string]struct{})
	// 预判是否需要改动全局公共定价：公共记录或无租户约束（直接调用）走公共定价事务。
	globalPricing := membership == nil
	if removePricing && !globalPricing {
		var scopeRows []Model
		if err := DB.Select("id", "owner_scope", "owner_id").Where("id IN ?", modelIDs).Find(&scopeRows).Error; err != nil {
			return result, err
		}
		for _, row := range scopeRows {
			if row.IsPublicResourceScope() {
				globalPricing = true
				break
			}
		}
	}
	deleteRecords := func(tx *gorm.DB) error {
		var records []Model
		if err := lockForUpdate(tx).Where("id IN ?", modelIDs).Order("id").Find(&records).Error; err != nil {
			return err
		}
		if len(records) != len(modelIDs) {
			return errors.New("selected models changed; reload before deleting")
		}
		for _, record := range records {
			if membership != nil && !membership.CanManage(record.OwnerScope, record.OwnerId) {
				return errors.New("selected models are outside the manageable scope")
			}
			if removeFromChannels && record.NameRule != NameRuleExact {
				return errors.New("only exact-match models can be removed from channels")
			}
			scope, ownerId := record.NormalizeResourceScope()
			names[record.ModelName] = struct{}{}
			if membership == nil || scope == ResourceScopePublic {
				globalNames[record.ModelName] = struct{}{}
			} else {
				key := tenantPricingKey{scope: scope, ownerId: ownerId}
				if tenantNames[key] == nil {
					tenantNames[key] = make(map[string]struct{})
				}
				tenantNames[key][record.ModelName] = struct{}{}
			}
		}
		if removeFromChannels {
			var channels []Channel
			// 只读取路由所需字段并按固定顺序加锁，在元数据同一事务内更新渠道模型和 abilities。
			if err := lockForUpdate(tx).Select("id", "models", "status", "group", "priority", "weight", "tag", "owner_scope", "owner_id").Order("id").Find(&channels).Error; err != nil {
				return err
			}
			for _, channel := range channels {
				// 只移除当前用户可管理渠道上的模型名，避免租户管理员影响公共或他人渠道。
				if membership != nil && !membership.CanManage(channel.OwnerScope, channel.OwnerId) {
					continue
				}
				models := channel.GetModels()
				remaining := make([]string, 0, len(models))
				for _, name := range models {
					if _, remove := names[strings.TrimSpace(name)]; !remove {
						remaining = append(remaining, name)
					}
				}
				if len(remaining) == len(models) {
					continue
				}
				channel.Models = strings.Join(remaining, ",")
				if err := tx.Model(&Channel{}).Where("id = ?", channel.Id).Update("models", channel.Models).Error; err != nil {
					return err
				}
				if err := channel.UpdateAbilities(tx); err != nil {
					return err
				}
				result.UpdatedChannels++
			}
		}
		if err := tx.Where("id IN ?", modelIDs).Delete(&Model{}).Error; err != nil {
			return err
		}
		if removePricing {
			for key, modelNames := range tenantNames {
				if err := removeTenantModelPricing(tx, key.scope, key.ownerId, modelNames); err != nil {
					return err
				}
			}
		}
		result.DeletedCount = len(records)
		return nil
	}
	var err error
	if removePricing && globalPricing {
		// Use the pricing mutation path so both option persistence and runtime
		// publication stay serialized with ordinary pricing saves. All database
		// writes share one transaction; runtime prices publish only after commit.
		metadataMutationMu.Lock()
		defer metadataMutationMu.Unlock()
		err = mutateModelPricingOptions(func(tx *gorm.DB, values map[string]map[string]any) error {
			if err := lockMetadataMutation(tx); err != nil {
				return err
			}
			if err := deleteRecords(tx); err != nil {
				return err
			}
			for _, entries := range values {
				for name := range globalNames {
					delete(entries, name)
				}
			}
			return nil
		})
	} else {
		err = metadataTransaction(deleteRecords)
	}
	if err != nil {
		return ModelDeleteResult{}, err
	}
	if removePricing && globalPricing {
		// The other path bumps in metadataTransaction.
		BumpSyncTopic(SyncTopicModels)
	}
	if result.UpdatedChannels > 0 {
		InitChannelCache()
		BumpSyncTopic(SyncTopicChannels)
	}
	RefreshPricing()
	return result, nil
}

func GetVendorModelCounts(membership *TenantScopeMembership) (map[int64]int64, error) {
	records, err := GetAllModels(membership, 0, -1)
	if err != nil {
		return nil, err
	}
	m := make(map[int64]int64)
	for _, record := range records {
		m[int64(record.VendorID)]++
	}
	return m, nil
}

func GetAllModels(membership *TenantScopeMembership, offset int, limit int) ([]*Model, error) {
	models, _, err := SearchModels(membership, "", "", "", "", offset, limit)
	return models, err
}

// ModelConnection describes an enabled route independently of catalog visibility or price.
type ModelConnection struct {
	AbilityWithChannel
	ChannelName string `json:"channel_name"`
	ResourceScope
}

func GetModelConnections(membership *TenantScopeMembership) ([]ModelConnection, error) {
	var connections []ModelConnection
	// abilities 表没有归属列，归属条件解析到 channels 表的列上。
	query := DB.Table("abilities").
		Select("abilities.*, channels.type as channel_type, channels.name as channel_name, channels.owner_scope as owner_scope, channels.owner_id as owner_id").
		Joins("JOIN channels ON abilities.channel_id = channels.id").
		Where("abilities.enabled = ? AND channels.status = ?", true, common.ChannelStatusEnabled)
	query = membership.ApplyManagedScope(query)
	err := query.
		Order("abilities.model, abilities.channel_id").
		Scan(&connections).Error
	return connections, err
}

func normalizeLookupValues(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	normalized := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		normalized = append(normalized, value)
	}
	return normalized
}

func GetPreferredModelOwnerChannelTypes(modelNames []string, groups []string) (map[string]int, error) {
	return preferredModelOwnerChannelTypes(modelNames, groups, nil, false)
}

// GetPreferredModelOwnerChannelTypesInTenantScope 在租户可见渠道范围内解析模型的首选渠道类型。
func GetPreferredModelOwnerChannelTypesInTenantScope(modelNames []string, groups []string, tenant *TenantContext) (map[string]int, error) {
	return preferredModelOwnerChannelTypes(modelNames, groups, tenant, true)
}

func preferredModelOwnerChannelTypes(modelNames []string, groups []string, tenant *TenantContext, applyTenantFilter bool) (map[string]int, error) {
	result := make(map[string]int)
	modelNames = normalizeLookupValues(modelNames)
	if len(modelNames) == 0 {
		return result, nil
	}

	type row struct {
		Model       string
		ChannelType int
	}
	var rows []row

	query := DB.Table("abilities").
		Select("abilities.model as model, channels.type as channel_type").
		Joins("JOIN channels ON abilities.channel_id = channels.id").
		Where("abilities.model IN ? AND abilities.enabled = ? AND channels.status = ?", modelNames, true, common.ChannelStatusEnabled).
		Order("COALESCE(abilities.priority, 0) DESC").
		Order("abilities.weight DESC").
		Order("abilities.channel_id ASC")

	groups = normalizeLookupValues(groups)
	if len(groups) > 0 {
		query = query.Where("abilities."+commonGroupCol+" IN ?", groups)
	}
	if applyTenantFilter {
		query = applyTenantScopeFilter(query, tenant)
	}

	if err := query.Scan(&rows).Error; err != nil {
		return nil, err
	}

	for _, r := range rows {
		if _, ok := result[r.Model]; ok {
			continue
		}
		result[r.Model] = r.ChannelType
	}
	return result, nil
}

func SearchModels(membership *TenantScopeMembership, keyword string, vendor string, status string, syncOfficial string, offset int, limit int) ([]*Model, int64, error) {
	visibility, err := loadModelVisibility(membership)
	if err != nil {
		return nil, 0, err
	}
	return searchModels(membership, visibility, keyword, vendor, status, syncOfficial, offset, limit)
}

func searchModels(membership *TenantScopeMembership, visibility *modelVisibility, keyword string, vendor string, status string, syncOfficial string, offset int, limit int) ([]*Model, int64, error) {
	var models []*Model
	// 租户管理员可见公共归属以及自己可管理归属的模型元数据。
	db := membership.ApplyManagedScope(DB.Model(&Model{}))
	if keyword != "" {
		like := "%" + keyword + "%"
		db = db.Where("model_name LIKE ? OR description LIKE ? OR tags LIKE ?", like, like, like)
	}
	if vendor != "" {
		if vid, err := strconv.Atoi(vendor); err == nil {
			db = db.Where("models.vendor_id = ?", vid)
		} else {
			db = db.Joins("JOIN vendors ON vendors.id = models.vendor_id").Where("vendors.name LIKE ?", "%"+vendor+"%")
		}
	}
	if statusValue, ok := parseModelStatusFilter(status); ok {
		db = db.Where("models.status = ?", statusValue)
	}
	if syncValue, ok := parseModelSyncFilter(syncOfficial); ok {
		db = db.Where("models.sync_official = ?", syncValue)
	}
	if !visibility.needsFiltering() {
		var total int64
		if err := db.Count(&total).Error; err != nil {
			return nil, 0, err
		}
		if err := db.Order("models.id DESC").Offset(offset).Limit(limit).Find(&models).Error; err != nil {
			return nil, 0, err
		}
		return models, total, nil
	}
	// 白名单过滤依赖归属链，需在内存过滤后再计算总数与分页。
	var candidates []Model
	if err := db.Order("models.id DESC").Find(&candidates).Error; err != nil {
		return nil, 0, err
	}
	filtered := make([]*Model, 0, len(candidates))
	for i := range candidates {
		if visibility.allowsRecord(&candidates[i]) {
			filtered = append(filtered, &candidates[i])
		}
	}
	total := int64(len(filtered))
	if offset < 0 {
		offset = 0
	}
	if offset >= len(filtered) {
		return []*Model{}, total, nil
	}
	end := len(filtered)
	if limit >= 0 && limit < end-offset {
		end = offset + limit
	}
	return filtered[offset:end], total, nil
}

// parseModelStatusFilter maps UI/API status values to the models.status column.
// Returns ok=false when no status filter should be applied.
func parseModelStatusFilter(status string) (value int, ok bool) {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "all":
		return 0, false
	case "enabled", "1":
		return 1, true
	case "disabled", "0":
		return 0, true
	default:
		n, err := strconv.Atoi(status)
		if err != nil {
			return 0, false
		}
		return n, true
	}
}

// parseModelSyncFilter maps UI/API sync values to the models.sync_official column.
// Returns ok=false when no sync filter should be applied.
func parseModelSyncFilter(syncOfficial string) (value int, ok bool) {
	switch strings.ToLower(strings.TrimSpace(syncOfficial)) {
	case "", "all":
		return 0, false
	case "yes", "1":
		return 1, true
	case "no", "0":
		return 0, true
	default:
		n, err := strconv.Atoi(syncOfficial)
		if err != nil {
			return 0, false
		}
		return n, true
	}
}
