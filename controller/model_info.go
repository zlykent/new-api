package controller

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

type modelInfoMetadata struct {
	Id          int      `json:"id,omitempty"`
	Description string   `json:"description,omitempty"`
	Icon        string   `json:"icon,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	VendorID    int      `json:"vendor_id,omitempty"`
	Endpoints   any      `json:"endpoints,omitempty"`
	Status      int      `json:"status"`
	NameRule    int      `json:"name_rule,omitempty"`
}

type modelInfoItem struct {
	ModelName string            `json:"model_name"`
	ModelInfo model.JSONObject  `json:"model_info"`
	Metadata  modelInfoMetadata `json:"metadata"`
}

func splitModelTags(raw string) []string {
	var tags []string
	for part := range strings.SplitSeq(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			tags = append(tags, trimmed)
		}
	}
	return tags
}

func parseModelEndpoints(raw string) any {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	var value any
	if err := common.UnmarshalJsonStr(trimmed, &value); err != nil {
		return trimmed
	}
	return value
}

func buildModelInfoMetadata(record *model.Model) modelInfoMetadata {
	if record == nil {
		return modelInfoMetadata{Status: 1}
	}
	return modelInfoMetadata{
		Id:          record.Id,
		Description: record.Description,
		Icon:        record.Icon,
		Tags:        splitModelTags(record.Tags),
		VendorID:    record.VendorID,
		Endpoints:   parseModelEndpoints(record.Endpoints),
		Status:      record.Status,
		NameRule:    record.NameRule,
	}
}

// GetAdminModelInfo 列出当前用户管理范围内的模型及其自定义 model_info 元数据。
// 同一模型名存在公共与租户层级的多条记录时，只返回层级最高的一条
// （项目 > 团队 > 组织 > 公共，同层取 id 较大者），保持首次出现顺序。
func GetAdminModelInfo(c *gin.Context) {
	membership, ok := loadRequestTenantScope(c)
	if !ok {
		return
	}
	records, _, err := model.SearchModels(membership, "", "", "", "", 0, -1)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	requested := strings.TrimSpace(c.Query("model"))
	selected := make([]*model.Model, 0, len(records))
	selectedIndex := make(map[string]int, len(records))
	ranks := make([]int, 0, len(records))
	scopeRanks := map[string]int{
		model.ResourceScopePublic:       0,
		model.ResourceScopeOrganization: 1,
		model.ResourceScopeTeam:         2,
		model.ResourceScopeProject:      3,
	}
	for _, record := range records {
		if requested != "" && record.ModelName != requested {
			continue
		}
		scope, _ := record.NormalizeResourceScope()
		recordRank := scopeRanks[scope]
		index, exists := selectedIndex[record.ModelName]
		if exists {
			if recordRank < ranks[index] || (recordRank == ranks[index] && record.Id <= selected[index].Id) {
				continue
			}
			selected[index] = record
			ranks[index] = recordRank
			continue
		}
		selectedIndex[record.ModelName] = len(selected)
		selected = append(selected, record)
		ranks = append(ranks, recordRank)
	}
	items := make([]modelInfoItem, 0, len(selected))
	for _, record := range selected {
		info := record.ModelInfo
		if info == nil {
			info = model.JSONObject{}
		}
		items = append(items, modelInfoItem{
			ModelName: record.ModelName,
			ModelInfo: info,
			Metadata:  buildModelInfoMetadata(record),
		})
	}
	common.ApiSuccess(c, items)
}

// GetModelInfo exposes the model_info metadata of every model the requesting
// API key may use. Custom parameters merge layer by layer with increasing
// priority: public model record, organization params (assigned by the system
// administrator), organization admins' own per-model params, organization
// model record, team, then project. Within a layer the assigned custom params
// are applied before the tenant admins' own per-model params, and the layer's
// own model record is applied last.
func GetModelInfo(c *gin.Context) {
	policy := requestModelListPolicy(c)
	groups, err := getModelListGroups(c)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	tenant, _ := common.GetContextKeyType[*model.TenantContext](c, constant.ContextKeyTenantInfo)
	available := make([]string, 0)
	for _, modelName := range service.GetGroupsEnabledModelsInTenantScope(groups.ownerGroups, tenant) {
		if policy.allows(modelName) {
			available = append(available, modelName)
		}
	}
	requested := strings.TrimSpace(c.Query("model"))
	if requested != "" {
		if !slices.Contains(available, requested) {
			c.JSON(http.StatusOK, gin.H{
				"error": types.OpenAIError{
					Message: fmt.Sprintf("The model '%s' does not exist", requested),
					Type:    "invalid_request_error",
					Param:   "model",
					Code:    "model_not_found",
				},
			})
			return
		}
		available = []string{requested}
	}
	layers, err := model.ResolveModelMetadataLayersForNamesWithTenant(available, tenant)
	if err != nil {
		respondTenantError(c, http.StatusInternalServerError, "Failed to load model info")
		return
	}
	items := make([]modelInfoItem, 0, len(available))
	for _, modelName := range available {
		meta := buildModelInfoMetadata(layers.Resolve(modelName))
		meta.Id = 0
		meta.NameRule = 0
		items = append(items, modelInfoItem{
			ModelName: modelName,
			ModelInfo: mergeModelInfoLayers(layers, tenant, modelName),
			Metadata:  meta,
		})
	}
	common.ApiSuccess(c, items)
}

func applyModelInfoRecord(merged model.JSONObject, record *model.Model) {
	if record == nil || len(record.ModelInfo) == 0 {
		return
	}
	maps.Copy(merged, map[string]any(record.ModelInfo))
}

func applyTenantCustomParams(merged model.JSONObject, policy *model.TenantPolicy, modelName string) {
	if policy == nil {
		return
	}
	if len(policy.CustomParams) > 0 {
		maps.Copy(merged, map[string]any(policy.CustomParams))
	}
	if perModel, ok := policy.ModelCustomParams[modelName].(map[string]any); ok {
		maps.Copy(merged, perModel)
	}
}

func applyOwnModelCustomParams(merged model.JSONObject, policy *model.TenantPolicy, modelName string) {
	if policy == nil {
		return
	}
	if perModel, ok := policy.OwnModelCustomParams[modelName].(map[string]any); ok {
		maps.Copy(merged, perModel)
	}
}

// mergeModelInfoLayers 按优先级由低到高逐层合并自定义参数：系统管理员设置的公共模型
// → 系统管理员分配给组织的模型自定义参数 → 组织管理员设置的自有模型参数 → 团队 → 项目。
// 同一层级内先应用系统管理员分配的全局与按模型参数，再应用该层管理员保存的自有按模型
// 参数，最后应用本层归属模型的 model_info；后应用的同名键覆盖前面的值，未出现的键保留
// 合并结果。
func mergeModelInfoLayers(layers *model.ModelMetadataLayers, tenant *model.TenantContext, modelName string) model.JSONObject {
	merged := model.JSONObject{}
	if layers == nil {
		return merged
	}
	applyModelInfoRecord(merged, layers.Public[modelName])
	if tenant != nil && tenant.Organization != nil {
		applyTenantCustomParams(merged, &tenant.Organization.TenantPolicy, modelName)
		applyOwnModelCustomParams(merged, &tenant.Organization.TenantPolicy, modelName)
	}
	applyModelInfoRecord(merged, layers.Organization[modelName])
	if tenant != nil && tenant.Team != nil {
		applyTenantCustomParams(merged, &tenant.Team.TenantPolicy, modelName)
		applyOwnModelCustomParams(merged, &tenant.Team.TenantPolicy, modelName)
	}
	applyModelInfoRecord(merged, layers.Team[modelName])
	if tenant != nil && tenant.Project != nil {
		applyTenantCustomParams(merged, &tenant.Project.TenantPolicy, modelName)
		applyOwnModelCustomParams(merged, &tenant.Project.TenantPolicy, modelName)
	}
	applyModelInfoRecord(merged, layers.Project[modelName])
	return merged
}
