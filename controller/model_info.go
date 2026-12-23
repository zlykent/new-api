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
	items := make([]modelInfoItem, 0, len(records))
	for _, record := range records {
		if requested != "" && record.ModelName != requested {
			continue
		}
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
// API key may use. Custom parameters configured on the model are the base;
// organization, team and project custom parameters override them (global keys
// first, then per-model keys) in that order.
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
	metadata, err := model.ResolveModelMetadataForNamesWithTenant(available, tenant)
	if err != nil {
		respondTenantError(c, http.StatusInternalServerError, "Failed to load model info")
		return
	}
	items := make([]modelInfoItem, 0, len(available))
	for _, modelName := range available {
		record := metadata[modelName]
		var base model.JSONObject
		if record != nil {
			base = record.ModelInfo
		}
		meta := buildModelInfoMetadata(record)
		meta.Id = 0
		meta.NameRule = 0
		items = append(items, modelInfoItem{
			ModelName: modelName,
			ModelInfo: mergeTenantCustomParams(base, tenant, modelName),
			Metadata:  meta,
		})
	}
	common.ApiSuccess(c, items)
}

func mergeTenantCustomParams(base model.JSONObject, tenant *model.TenantContext, modelName string) model.JSONObject {
	merged := make(model.JSONObject, len(base))
	maps.Copy(merged, base)
	if tenant == nil {
		return merged
	}
	policies := make([]*model.TenantPolicy, 0, 3)
	if tenant.Organization != nil {
		policies = append(policies, &tenant.Organization.TenantPolicy)
	}
	if tenant.Team != nil {
		policies = append(policies, &tenant.Team.TenantPolicy)
	}
	if tenant.Project != nil {
		policies = append(policies, &tenant.Project.TenantPolicy)
	}
	for _, policy := range policies {
		if len(policy.CustomParams) > 0 {
			maps.Copy(merged, map[string]any(policy.CustomParams))
		}
		if perModel, ok := policy.ModelCustomParams[modelName].(map[string]any); ok {
			maps.Copy(merged, perModel)
		}
	}
	return merged
}
