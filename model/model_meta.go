package model

import (
	"errors"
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

// ResolveModelMetadataForNamesWithTenant 按公共、组织、团队、项目由低到高的优先级解析
// 模型元数据，租户归属记录覆盖公共归属记录；未指定租户时仅使用公共归属。
func ResolveModelMetadataForNamesWithTenant(names []string, tenant *TenantContext) (map[string]*Model, error) {
	if len(names) == 0 {
		return map[string]*Model{}, nil
	}
	var records []Model
	if err := ApplyPublicResourceScope(DB.Model(&Model{})).Find(&records).Error; err != nil {
		return nil, err
	}
	resolved := resolveModelMetadata(records, names)
	if tenant == nil {
		return resolved, nil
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
	layers := []struct {
		scope   string
		ownerId int
	}{
		{ResourceScopeOrganization, organizationId},
		{ResourceScopeTeam, teamId},
		{ResourceScopeProject, projectId},
	}
	for _, layer := range layers {
		if layer.ownerId <= 0 {
			continue
		}
		var layerRecords []Model
		if err := DB.Where("owner_scope = ? AND owner_id = ?", layer.scope, layer.ownerId).Find(&layerRecords).Error; err != nil {
			return nil, err
		}
		for name, record := range resolveModelMetadata(layerRecords, names) {
			resolved[name] = record
		}
	}
	return resolved, nil
}

// FillModelSquareStates applies the same metadata policy as the public catalog
// to live routes, then aggregates concrete models for metadata rule rows.
func FillModelSquareStates(membership *TenantScopeMembership, rows []*Model, configured map[string][]int, connections []ModelConnection) error {
	var metadata []Model
	if err := membership.ApplyManagedScope(DB.Model(&Model{})).Find(&metadata).Error; err != nil {
		return err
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
	available := make(map[string]bool)
	for _, connection := range connections {
		available[connection.Model] = true
	}
	stateFor := func(scopeKey metadataScopeKey, name string) ModelSquareState {
		policy := publicResolved[name]
		if scopeKey != publicKey {
			if scoped := resolvedByScope[scopeKey][name]; scoped != nil {
				policy = scoped
			}
		}
		if policy != nil && policy.Status != 1 {
			return ModelSquareHidden
		}
		if available[name] {
			return ModelSquareVisible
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
		for name := range configured {
			if !row.MatchesName(name) {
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

// GetConfiguredModelChannels includes disabled channels and reads no credentials.
func GetConfiguredModelChannels(membership *TenantScopeMembership) (map[string][]int, error) {
	var channels []Channel
	if err := membership.ApplyManagedScope(DB.Select("id", "models")).Find(&channels).Error; err != nil {
		return nil, err
	}
	configured := make(map[string][]int)
	for _, channel := range channels {
		for _, name := range normalizeLookupValues(channel.GetModels()) {
			configured[name] = append(configured[name], channel.Id)
		}
	}
	return configured, nil
}

// SearchModelsWithChannels augments metadata with concrete configured names.
// Synthetic rows never persist and never affect the public pricing catalog.
func SearchModelsWithChannels(membership *TenantScopeMembership, keyword, vendor, status, syncOfficial string, offset, limit int) ([]*Model, int64, error) {
	records, _, err := SearchModels(membership, keyword, vendor, status, syncOfficial, 0, -1)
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
		var exactNames []string
		if err := membership.ApplyManagedScope(DB.Model(&Model{})).Where("name_rule = ?", NameRuleExact).Pluck("model_name", &exactNames).Error; err != nil {
			return nil, 0, err
		}
		for _, name := range exactNames {
			delete(configured, name)
		}
		names := make([]string, 0, len(configured))
		for name := range configured {
			if keyword == "" || strings.Contains(strings.ToLower(name), strings.ToLower(keyword)) {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		for _, name := range names {
			records = append(records, &Model{ModelName: name, NameRule: NameRuleExact})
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
	})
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
	})
}

func (mi *Model) Delete() error {
	_, err := DeleteModelMetadata(nil, []int{mi.Id}, false, false)
	return err
}

type ModelDeleteResult struct {
	DeletedCount    int `json:"deleted_count"`
	UpdatedChannels int `json:"updated_channels"`
}

// DeleteModelMetadata 删除模型元数据；非全局管理员只能删除自己可管理归属的记录，
// 且移除渠道模型名时只影响自己可管理的渠道。渠道移除要求模型为精确匹配记录；
// 移除定价时按名称清理，不展开元数据匹配规则。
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
	deleteRecords := func(tx *gorm.DB) error {
		var records []Model
		if err := lockForUpdate(tx).Where("id IN ?", modelIDs).Order("id").Find(&records).Error; err != nil {
			return err
		}
		if len(records) != len(modelIDs) {
			return errors.New("selected models changed; reload before deleting")
		}
		for _, record := range records {
			if membership != nil && !membership.All && !membership.CanManage(record.OwnerScope, record.OwnerId) {
				return errors.New("selected models are outside the manageable scope")
			}
			if removeFromChannels && record.NameRule != NameRuleExact {
				return errors.New("only exact-match models can be removed from channels")
			}
			names[record.ModelName] = struct{}{}
		}
		if removeFromChannels {
			var channels []Channel
			// 只读取路由所需字段并按固定顺序加锁，在元数据同一事务内更新渠道模型和 abilities。
			if err := lockForUpdate(tx).Select("id", "models", "status", "group", "priority", "weight", "tag", "owner_scope", "owner_id").Order("id").Find(&channels).Error; err != nil {
				return err
			}
			for _, channel := range channels {
				// 只移除当前用户可管理渠道上的模型名，避免租户管理员影响公共或他人渠道。
				if membership != nil && !membership.All && !membership.CanManage(channel.OwnerScope, channel.OwnerId) {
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
		result.DeletedCount = len(records)
		return nil
	}
	var err error
	if removePricing {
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
				for name := range names {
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
	if removePricing {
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
	var stats []struct {
		VendorID int64
		Count    int64
	}
	if err := membership.ApplyManagedScope(DB.Model(&Model{})).
		Select("vendor_id as vendor_id, count(*) as count").
		Group("vendor_id").
		Scan(&stats).Error; err != nil {
		return nil, err
	}
	m := make(map[int64]int64, len(stats))
	for _, s := range stats {
		m[s.VendorID] = s.Count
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
}

func GetModelConnections(membership *TenantScopeMembership) ([]ModelConnection, error) {
	var connections []ModelConnection
	// abilities 表没有归属列，归属条件解析到 channels 表的列上。
	query := DB.Table("abilities").
		Select("abilities.*, channels.type as channel_type, channels.name as channel_name").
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
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := db.Order("models.id DESC").Offset(offset).Limit(limit).Find(&models).Error; err != nil {
		return nil, 0, err
	}
	return models, total, nil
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
