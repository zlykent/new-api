package controller

import (
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

// GetAllModelsMeta 获取模型列表（分页）
func GetAllModelsMeta(c *gin.Context) {
	listModelsMeta(c, "", "")
}

// SearchModelsMeta 搜索模型列表
func SearchModelsMeta(c *gin.Context) {
	listModelsMeta(c, c.Query("keyword"), c.Query("vendor"))
}

func listModelsMeta(c *gin.Context, keyword, vendor string) {
	squareState := model.ModelSquareState(c.Query("square_state"))
	switch squareState {
	case "", model.ModelSquareVisible, model.ModelSquareUnavailable, model.ModelSquareHidden, model.ModelSquarePartial:
	default:
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid model square state"})
		return
	}

	pageInfo := common.GetPageQuery(c)
	if squareState != "" && (pageInfo.GetPage() < 1 || pageInfo.GetPageSize() < 1) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid pagination"})
		return
	}
	membership, ok := loadRequestTenantScope(c)
	if !ok {
		return
	}
	offset, limit := pageInfo.GetStartIdx(), pageInfo.GetPageSize()
	if squareState != "" {
		// 可见性依赖实时渠道与元数据规则，需要在补齐状态后、计数和分页前筛选。
		offset, limit = 0, -1
	}
	search := model.SearchModels
	if c.Query("include_channel_models") == "true" {
		search = model.SearchModelsWithChannels
	}
	modelsMeta, total, err := search(membership, keyword, vendor, c.Query("status"), c.Query("sync_official"), offset, limit)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if err := enrichModels(membership, modelsMeta); err != nil {
		common.ApiError(c, err)
		return
	}
	if squareState != "" {
		filtered := make([]*model.Model, 0, len(modelsMeta))
		for _, metadata := range modelsMeta {
			if metadata.SquareState == squareState {
				filtered = append(filtered, metadata)
			}
		}
		total = int64(len(filtered))
		start := len(filtered)
		if pageInfo.GetPage()-1 <= len(filtered)/pageInfo.GetPageSize() {
			start = (pageInfo.GetPage() - 1) * pageInfo.GetPageSize()
		}
		end := min(start+pageInfo.GetPageSize(), len(filtered))
		modelsMeta = filtered[start:end]
	}

	vendorCounts, _ := model.GetVendorModelCounts(membership)
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(modelsMeta)
	common.ApiSuccess(c, gin.H{
		"items":         modelsMeta,
		"total":         total,
		"page":          pageInfo.GetPage(),
		"page_size":     pageInfo.GetPageSize(),
		"vendor_counts": vendorCounts,
	})
}

// GetModelMeta 根据 ID 获取单条模型信息
func GetModelMeta(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	membership, ok := loadRequestTenantScope(c)
	if !ok {
		return
	}
	var m model.Model
	if err := model.DB.First(&m, id).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	if !checkResourceScopeView(c, membership, m.OwnerScope, m.OwnerId) {
		return
	}
	if err := enrichModels(membership, []*model.Model{&m}); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, &m)
}

// CreateModelMeta 新建模型，归属必须在当前用户可管理范围内。
func CreateModelMeta(c *gin.Context) {
	var m model.Model
	if err := c.ShouldBindJSON(&m); err != nil {
		common.ApiError(c, err)
		return
	}
	if m.ModelName == "" {
		common.ApiErrorT(c, "Model name cannot be empty")
		return
	}
	if err := model.ValidateMetadataValues(model.MetadataValues{Endpoints: m.Endpoints, Status: m.Status, NameRule: m.NameRule}); err != nil {
		common.ApiError(c, err)
		return
	}
	membership, ok := loadRequestTenantScope(c)
	if !ok {
		return
	}
	ownerScope, ownerId, resolved := resolveManagedResourceScope(c, membership, m.OwnerScope, m.OwnerId)
	if !resolved {
		return
	}
	m.OwnerScope, m.OwnerId = ownerScope, ownerId
	// 名称冲突只在相同归属范围内检查
	if dup, err := model.IsModelNameDuplicated(0, m.ModelName, ownerScope, ownerId); err != nil {
		common.ApiError(c, err)
		return
	} else if dup {
		common.ApiErrorT(c, "Model name already exists")
		return
	}

	if err := m.Insert(); err != nil {
		common.ApiError(c, err)
		return
	}
	model.RefreshPricing()
	m.HasMetadata = m.Id > 0
	common.ApiSuccess(c, &m)
}

// UpdateModelMeta 更新模型，支持在可管理范围内转移归属。
func UpdateModelMeta(c *gin.Context) {
	statusOnly := c.Query("status_only") == "true"
	rawBody, err := c.GetRawData()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var m model.Model
	if err := common.Unmarshal(rawBody, &m); err != nil {
		common.ApiError(c, err)
		return
	}
	var requestData map[string]any
	if err := common.Unmarshal(rawBody, &requestData); err != nil {
		common.ApiError(c, err)
		return
	}
	if m.Id == 0 {
		common.ApiErrorT(c, "Missing model ID")
		return
	}
	membership, ok := loadRequestTenantScope(c)
	if !ok {
		return
	}
	var origin model.Model
	if err := model.DB.Select("id", "owner_scope", "owner_id", "model_name", "model_info").First(&origin, m.Id).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	if !checkResourceScopeManage(c, membership, origin.OwnerScope, origin.OwnerId) {
		return
	}
	originScope, originOwnerId := origin.NormalizeResourceScope()

	if statusOnly {
		if m.Status != 0 && m.Status != 1 {
			common.ApiErrorMsg(c, "invalid catalog visibility")
			return
		}
		// 只更新状态，防止误清空其他字段
		if err := model.DB.Model(&model.Model{}).Where("id = ?", m.Id).Update("status", m.Status).Error; err != nil {
			common.ApiError(c, err)
			return
		}
		model.BumpSyncTopic(model.SyncTopicModels)
		m.OwnerScope, m.OwnerId = originScope, originOwnerId
	} else {
		if strings.TrimSpace(m.ModelName) == "" {
			common.ApiErrorT(c, "Model name cannot be empty")
			return
		}
		if err := model.ValidateMetadataValues(model.MetadataValues{Endpoints: m.Endpoints, Status: m.Status, NameRule: m.NameRule}); err != nil {
			common.ApiError(c, err)
			return
		}
		// 归属变更同时校验新旧归属：原归属必须可管理（上方已校验），新归属也必须在可管理范围内。
		_, scopeProvided := requestData["owner_scope"]
		_, ownerIdProvided := requestData["owner_id"]
		newOwnerScope, newOwnerId := originScope, originOwnerId
		if scopeProvided || ownerIdProvided {
			scopeInput := originScope
			if scopeProvided {
				scopeInput = m.OwnerScope
			}
			ownerIdInput := 0
			if ownerIdProvided {
				ownerIdInput = m.OwnerId
			} else if scopeProvided && strings.EqualFold(strings.TrimSpace(m.OwnerScope), strings.TrimSpace(originScope)) {
				ownerIdInput = originOwnerId
			}
			resolvedScope, resolvedId, resolved := resolveManagedResourceScope(c, membership, scopeInput, ownerIdInput)
			if !resolved {
				return
			}
			newOwnerScope, newOwnerId = resolvedScope, resolvedId
		}
		m.OwnerScope, m.OwnerId = newOwnerScope, newOwnerId
		// 名称冲突只在相同归属范围内检查
		if dup, err := model.IsModelNameDuplicated(m.Id, m.ModelName, newOwnerScope, newOwnerId); err != nil {
			common.ApiError(c, err)
			return
		} else if dup {
			common.ApiErrorT(c, "Model name already exists")
			return
		}
		// 未传 model_info 时保留已保存的自定义参数，传 {} 可清空。
		if m.ModelInfo == nil {
			m.ModelInfo = origin.ModelInfo
		}

		if err := m.Update(); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	model.RefreshPricing()
	m.HasMetadata = m.Id > 0
	common.ApiSuccess(c, &m)
}

// DeleteModelMeta 删除模型
func DeleteModelMeta(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	removeFromChannels, err := strconv.ParseBool(c.DefaultQuery("remove_from_channels", "false"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	removePricing, err := strconv.ParseBool(c.DefaultQuery("remove_pricing", "false"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	membership, ok := loadRequestTenantScope(c)
	if !ok {
		return
	}
	var target model.Model
	if err := model.DB.Select("id", "owner_scope", "owner_id").First(&target, id).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	if !checkResourceScopeManage(c, membership, target.OwnerScope, target.OwnerId) {
		return
	}
	// 公共定价仍由超级管理员管理；租户归属记录的定价随模型由对应管理者清理。
	if removePricing && target.IsPublicResourceScope() && c.GetInt("role") != common.RoleRootUser {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Model pricing is managed by a super administrator."})
		return
	}
	result, err := model.DeleteModelMetadata(membership, []int{id}, removeFromChannels, removePricing)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "model.delete", map[string]any{"model_ids": []int{id}, "remove_from_channels": removeFromChannels, "remove_pricing": removePricing, "updated_channels": result.UpdatedChannels})
	common.ApiSuccess(c, result)
}

func BatchDeleteModelMeta(c *gin.Context) {
	var request struct {
		ModelIDs           []int `json:"model_ids"`
		RemoveFromChannels bool  `json:"remove_from_channels"`
		RemovePricing      bool  `json:"remove_pricing"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		common.ApiError(c, err)
		return
	}
	membership, ok := loadRequestTenantScope(c)
	if !ok {
		return
	}
	if len(request.ModelIDs) > 0 {
		var targets []model.Model
		if err := model.DB.Select("id", "owner_scope", "owner_id").Where("id IN ?", request.ModelIDs).Find(&targets).Error; err != nil {
			common.ApiError(c, err)
			return
		}
		for _, target := range targets {
			if !membership.CanManage(target.OwnerScope, target.OwnerId) {
				denyTenantScope(c)
				return
			}
			if request.RemovePricing && target.IsPublicResourceScope() && c.GetInt("role") != common.RoleRootUser {
				c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Model pricing is managed by a super administrator."})
				return
			}
		}
	}
	result, err := model.DeleteModelMetadata(membership, request.ModelIDs, request.RemoveFromChannels, request.RemovePricing)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "model.delete_batch", map[string]any{"model_ids": request.ModelIDs, "remove_from_channels": request.RemoveFromChannels, "remove_pricing": request.RemovePricing, "updated_channels": result.UpdatedChannels})
	common.ApiSuccess(c, result)
}

// enrichModels 保留已配置的 endpoints，并从启用路由推导连接信息，
// 包括目录中未展示的隐藏或未定价模型。
func enrichModels(membership *model.TenantScopeMembership, models []*model.Model) error {
	if len(models) == 0 {
		return nil
	}
	scopes, err := model.ResolveModelChannelScopes(models)
	if err != nil {
		return err
	}
	configured, err := model.GetConfiguredModelChannels(membership)
	if err != nil {
		return err
	}
	for _, metadata := range models {
		if metadata == nil {
			continue
		}
		metadata.HasMetadata = metadata.Id > 0
		channelIDs := make(map[int]struct{})
		for name, channels := range configured {
			if !metadata.MatchesName(name) {
				continue
			}
			for _, channel := range channels {
				if !scopes.AllowsRow(metadata, channel.ResourceScope) {
					continue
				}
				channelIDs[channel.ChannelId] = struct{}{}
			}
		}
		metadata.ConfiguredChannelCount = len(channelIDs)
	}
	connections, err := model.GetModelConnections(membership)
	if err != nil {
		return err
	}
	if err := model.FillModelSquareStates(membership, models, configured, connections, scopes); err != nil {
		return err
	}
	for _, metadata := range models {
		if metadata == nil {
			continue
		}
		channels := make(map[int]model.BoundChannel)
		groups := make(map[string]bool)
		names := make(map[string]bool)
		endpoints := make(map[string]bool)
		quotas := make(map[int]bool)
		for _, connection := range connections {
			name := connection.Model
			if !metadata.MatchesName(name) || !scopes.AllowsRow(metadata, connection.ResourceScope) {
				continue
			}
			names[name] = true
			groups[connection.Group] = true
			channels[connection.ChannelId] = model.BoundChannel{Name: connection.ChannelName, Type: connection.ChannelType}
			for _, endpoint := range model.GetModelSupportEndpointTypes(name) {
				endpoints[string(endpoint)] = true
			}
			for _, quota := range model.GetModelQuotaTypes(name) {
				quotas[quota] = true
			}
		}
		metadata.BoundChannels = nil
		metadata.EnableGroups = nil
		metadata.SupportedEndpoints = nil
		metadata.QuotaTypes = nil
		metadata.MatchedModels = nil
		for _, channel := range channels {
			metadata.BoundChannels = append(metadata.BoundChannels, channel)
		}
		sort.Slice(metadata.BoundChannels, func(i, j int) bool {
			a, b := metadata.BoundChannels[i], metadata.BoundChannels[j]
			if a.Name == b.Name {
				return a.Type < b.Type
			}
			return a.Name < b.Name
		})
		for group := range groups {
			metadata.EnableGroups = append(metadata.EnableGroups, group)
		}
		for endpoint := range endpoints {
			metadata.SupportedEndpoints = append(metadata.SupportedEndpoints, endpoint)
		}
		for quota := range quotas {
			metadata.QuotaTypes = append(metadata.QuotaTypes, quota)
		}
		sort.Strings(metadata.EnableGroups)
		sort.Strings(metadata.SupportedEndpoints)
		sort.Ints(metadata.QuotaTypes)
		if metadata.NameRule != model.NameRuleExact {
			for name := range names {
				metadata.MatchedModels = append(metadata.MatchedModels, name)
			}
			sort.Strings(metadata.MatchedModels)
			metadata.MatchedCount = len(names)
		}
	}
	return nil
}
