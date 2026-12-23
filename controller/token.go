package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type tokenAutoGroupsInput struct {
	Set    bool
	Groups []string
}

func (input *tokenAutoGroupsInput) UnmarshalJSON(data []byte) error {
	input.Set = true
	if strings.TrimSpace(string(data)) == "null" {
		input.Groups = nil
		return nil
	}
	return common.Unmarshal(data, &input.Groups)
}

type tokenRequest struct {
	model.Token
	AutoGroups tokenAutoGroupsInput `json:"auto_groups"`
	// 指针区分“未传”和显式 false：新建时未传即开启，更新时未传则保留原值。
	AllowUserQuotaQuery *bool `json:"allow_user_quota_query"`
	// 指针区分“未传”和显式 0：遮蔽内嵌 model.Token 的同名字段。
	TeamId           *int `json:"team_id"`
	ProjectId        *int `json:"project_id"`
	OrganizationId   *int `json:"organization_id"`
	IsServiceAccount bool `json:"is_service_account"`
}

type tokenResponse struct {
	*model.Token
	AutoGroups       []string `json:"auto_groups"`
	IsServiceAccount bool     `json:"is_service_account"`
}

func maxTokenQuota() int {
	quota, err := common.WalletQuotaFromDecimalStrict(
		decimal.NewFromInt(1_000_000_000).Mul(decimal.NewFromFloat(common.QuotaPerUnit)),
	)
	if err != nil {
		return common.MaxWalletQuota
	}
	return quota
}

func buildMaskedTokenResponse(token *model.Token) *tokenResponse {
	if token == nil {
		return nil
	}
	maskedToken := *token
	maskedToken.Key = token.GetMaskedKey()
	autoGroups, err := token.GetAutoGroups()
	if err != nil {
		common.SysError(common.LogText("failed to parse auto groups for token %d: %v", token.Id, err))
		autoGroups = nil
	}
	if len(autoGroups) == 0 {
		autoGroups = nil
	}
	return &tokenResponse{Token: &maskedToken, AutoGroups: autoGroups, IsServiceAccount: maskedToken.UserId == 0}
}

func buildMaskedTokenResponses(tokens []*model.Token) []*tokenResponse {
	maskedTokens := make([]*tokenResponse, 0, len(tokens))
	for _, token := range tokens {
		maskedTokens = append(maskedTokens, buildMaskedTokenResponse(token))
	}
	return maskedTokens
}

// getManageableToken loads a token the user owns, or a service account token
// the user administers. teamManaged reports whether the token belongs to a
// team or organization scope the user manages rather than to the user
// directly. Personal tokens are only manageable by their owner.
func getManageableToken(c *gin.Context, tokenId, userId int) (*model.Token, bool, error) {
	token, err := model.GetTokenByIds(tokenId, userId)
	if err == nil {
		return token, false, nil
	}
	if tokenId <= 0 || userId <= 0 {
		return nil, false, err
	}
	existing, lookupErr := model.GetTokenById(tokenId)
	if lookupErr != nil || existing.UserId != 0 {
		return nil, false, err
	}
	if !canManageServiceAccountToken(existing, userId) {
		return nil, false, err
	}
	return existing, true, nil
}

// canManageServiceAccountToken reports whether the user administers the scope
// that owns a service account token.
func canManageServiceAccountToken(token *model.Token, userId int) bool {
	if token.TeamId > 0 {
		team, err := model.GetTeamById(token.TeamId)
		if err != nil {
			return false
		}
		return resolveTeamAccess(team, userId) >= teamAccessTeamAdmin
	}
	if token.OrganizationId > 0 {
		return isOrganizationAdmin(token.OrganizationId, userId)
	}
	return false
}

// tokenEnableBlockedReason returns the user-facing error when a token cannot be
// enabled because it is expired or exhausted.
func tokenEnableBlockedReason(token *model.Token) error {
	if token.Status == common.TokenStatusExpired && token.ExpiredTime <= common.GetTimestamp() && token.ExpiredTime != -1 {
		return common.NewMessage("Token has expired and cannot be enabled. Please modify the expiration time or set it to never expire")
	}
	if token.Status == common.TokenStatusExhausted && token.RemainQuota <= 0 && !token.UnlimitedQuota {
		return common.NewMessage("Token quota is exhausted and cannot be enabled. Please modify the remaining quota or set it to unlimited")
	}
	return nil
}

func validateTokenProject(teamId, projectId int) error {
	if teamId < 0 || projectId < 0 {
		return common.NewMessage("Invalid parameters")
	}
	if projectId == 0 {
		return nil
	}
	if teamId <= 0 {
		return common.NewMessage("Project requires a team")
	}
	project, err := model.GetProjectById(projectId)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return common.NewMessage("Project not found")
		}
		return err
	}
	if project.TeamId != teamId {
		return common.NewMessage("Project not found")
	}
	return nil
}

func getTokenRequestUserGroup(c *gin.Context) (string, error) {
	if userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup); userGroup != "" {
		return userGroup, nil
	}
	if userGroup := c.GetString("group"); userGroup != "" {
		return userGroup, nil
	}
	return model.GetUserGroup(c.GetInt("id"), false)
}

func setTokenAutoGroups(c *gin.Context, token *model.Token, groups []string) bool {
	if len(groups) == 0 {
		if err := token.SetAutoGroups(nil); err != nil {
			common.ApiError(c, err)
			return false
		}
		return true
	}

	maxCount := setting.GetMaxTokenAutoGroups()
	if len(groups) > maxCount {
		common.ApiErrorT(c, "A token can select at most {{max}} Auto groups", map[string]any{"max": maxCount})
		return false
	}

	userGroup, err := getTokenRequestUserGroup(c)
	if err != nil {
		common.ApiError(c, err)
		return false
	}
	seen := make(map[string]struct{}, len(groups))
	for _, group := range groups {
		if _, ok := seen[group]; ok {
			common.ApiErrorT(c, "Auto group {{group}} is duplicated", map[string]any{"group": group})
			return false
		}
		seen[group] = struct{}{}
		if !service.IsUserSelectableGroup(userGroup, group) {
			common.ApiErrorT(c, "Auto group {{group}} is unavailable or unauthorized", map[string]any{"group": group})
			return false
		}
	}

	if err := token.SetAutoGroups(groups); err != nil {
		common.ApiError(c, err)
		return false
	}
	return true
}

func GetAllTokens(c *gin.Context) {
	userId := c.GetInt("id")
	membership, ok := loadRequestTenantScope(c)
	if !ok {
		return
	}
	pageInfo := common.GetPageQuery(c)
	tokens, err := model.GetVisibleTokens(userId, membership, pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	total, err := model.CountVisibleTokens(userId, membership)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(buildMaskedTokenResponses(tokens))
	common.ApiSuccess(c, pageInfo)
}

func SearchTokens(c *gin.Context) {
	userId := c.GetInt("id")
	membership, ok := loadRequestTenantScope(c)
	if !ok {
		return
	}
	keyword := c.Query("keyword")
	token := c.Query("token")

	pageInfo := common.GetPageQuery(c)

	tokens, total, err := model.SearchVisibleTokens(userId, keyword, token, membership, pageInfo.GetStartIdx(), pageInfo.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(buildMaskedTokenResponses(tokens))
	common.ApiSuccess(c, pageInfo)
}

func GetToken(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	userId := c.GetInt("id")
	token, _, err := getManageableToken(c, id, userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, buildMaskedTokenResponse(token))
}

func GetTokenAutoGroups(c *gin.Context) {
	userGroup, err := getTokenRequestUserGroup(c)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{
		"groups":    service.GetUserAutoGroup(userGroup),
		"max_count": setting.GetMaxTokenAutoGroups(),
	})
}

func GetTokenKey(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	userId := c.GetInt("id")
	if err != nil {
		common.ApiError(c, err)
		return
	}
	token, _, err := getManageableToken(c, id, userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	params := tokenAuditParams(c)
	params["id"], params["name"] = token.Id, token.Name
	common.SetContextKey(c, constant.ContextKeyTokenAuditSucceeded, true)
	common.ApiSuccess(c, gin.H{
		"key": token.GetFullKey(),
	})
}

func GetTokenStatus(c *gin.Context) {
	tokenId := c.GetInt("token_id")
	userId := c.GetInt("id")
	token, err := model.GetTokenByIds(tokenId, userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	expiredAt := token.ExpiredTime
	if expiredAt == -1 {
		expiredAt = 0
	}
	c.JSON(http.StatusOK, gin.H{
		"object":          "credit_summary",
		"total_granted":   token.RemainQuota,
		"total_used":      0, // not supported currently
		"total_available": token.RemainQuota,
		"expires_at":      expiredAt * 1000,
	})
}

func GetTokenUsage(c *gin.Context) {
	authHeader := c.GetHeader("Authorization")
	if authHeader == "" {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "No Authorization header",
		})
		return
	}

	parts := strings.Split(authHeader, " ")
	if len(parts) != 2 || strings.ToLower(parts[0]) != "bearer" {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "Invalid Bearer token",
		})
		return
	}
	tokenKey := parts[1]

	token, err := model.GetTokenByKey(strings.TrimPrefix(tokenKey, "sk-"), false)
	if err != nil {
		common.SysError(common.LogText("failed to get token by key: %s", err.Error()))
		common.ApiErrorI18n(c, i18n.MsgTokenGetInfoFailed)
		return
	}

	expiredAt := token.ExpiredTime
	if expiredAt == -1 {
		expiredAt = 0
	}

	data := gin.H{
		"object":               "token_usage",
		"name":                 token.Name,
		"total_granted":        token.RemainQuota + token.UsedQuota,
		"total_used":           token.UsedQuota,
		"total_available":      token.RemainQuota,
		"unlimited_quota":      token.UnlimitedQuota,
		"model_limits":         token.GetModelLimitsMap(),
		"model_limits_enabled": token.ModelLimitsEnabled,
		"expires_at":           expiredAt,
	}
	// 用户额度只在令牌允许时返回；IP 白名单已由 TokenAuthReadOnly 检查。
	if token.AllowUserQuotaQuery && token.UserId > 0 {
		userQuota, err := model.GetUserQuota(token.UserId, false)
		var userUsedQuota int
		if err == nil {
			userUsedQuota, err = model.GetUserUsedQuota(token.UserId)
		}
		if err != nil {
			common.SysError(common.LogText("failed to get user quota: %s", err.Error()))
			common.ApiErrorI18n(c, i18n.MsgTokenGetInfoFailed)
			return
		}
		data["user_quota"] = gin.H{
			"total_available": userQuota,
			"total_used":      userUsedQuota,
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    true,
		"message": "ok",
		"data":    data,
	})
}

func AddToken(c *gin.Context) {
	request := tokenRequest{}
	err := c.ShouldBindJSON(&request)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	userId := c.GetInt("id")
	token := request.Token
	if len(token.Name) > 50 {
		common.ApiErrorT(c, "Token name is too long")
		return
	}
	params := tokenAuditParams(c)
	params["name"] = token.Name
	// 非无限额度时，检查额度值是否超出有效范围
	if !token.UnlimitedQuota {
		if token.RemainQuota < 0 {
			common.ApiErrorT(c, "Quota value cannot be negative")
			return
		}
		maxQuotaValue := maxTokenQuota()
		if token.RemainQuota > maxQuotaValue {
			common.ApiErrorT(c, "Quota value exceeds valid range, maximum is {{max}}", map[string]any{"max": logger.FormatQuota(maxQuotaValue)})
			return
		}
	}
	teamId, projectId, organizationId := 0, 0, 0
	if request.TeamId != nil {
		teamId = *request.TeamId
	}
	if request.ProjectId != nil {
		projectId = *request.ProjectId
	}
	if request.OrganizationId != nil {
		organizationId = *request.OrganizationId
	}
	if teamId < 0 || projectId < 0 || organizationId < 0 {
		common.ApiError(c, common.NewMessage("Invalid parameters"))
		return
	}
	if request.IsServiceAccount && teamId <= 0 && organizationId <= 0 {
		common.ApiError(c, common.NewMessage("A service account key requires a team or organization"))
		return
	}
	if projectId > 0 && teamId <= 0 {
		common.ApiError(c, common.NewMessage("Project requires a team"))
		return
	}
	if teamId > 0 {
		team, teamErr := model.GetTeamById(teamId)
		if errors.Is(teamErr, gorm.ErrRecordNotFound) {
			common.ApiError(c, common.NewMessage("Team not found"))
			return
		}
		if teamErr != nil {
			common.ApiError(c, teamErr)
			return
		}
		access := resolveTeamAccess(team, userId)
		if access == teamAccessNone {
			common.ApiError(c, common.NewMessage("Team not found"))
			return
		}
		if request.IsServiceAccount && access < teamAccessTeamAdmin {
			common.ApiError(c, common.NewMessage("Only team admins can create service account keys"))
			return
		}
		if !request.IsServiceAccount {
			if _, memberErr := model.GetTeamMember(team.Id, userId); memberErr != nil {
				if errors.Is(memberErr, gorm.ErrRecordNotFound) {
					common.ApiError(c, common.NewMessage("You are not a member of this team"))
					return
				}
				common.ApiError(c, memberErr)
				return
			}
		}
		if organizationId > 0 && organizationId != team.OrganizationId {
			common.ApiError(c, common.NewMessage("Organization not found"))
			return
		}
		if err := validateTokenProject(teamId, projectId); err != nil {
			common.ApiError(c, err)
			return
		}
		// Team tokens derive their organization from the team at runtime.
		organizationId = 0
	} else if organizationId > 0 {
		if _, orgErr := model.GetOrganizationById(organizationId); orgErr != nil {
			if errors.Is(orgErr, gorm.ErrRecordNotFound) {
				common.ApiError(c, common.NewMessage("Organization not found"))
				return
			}
			common.ApiError(c, orgErr)
			return
		}
		if request.IsServiceAccount {
			if !isOrganizationAdmin(organizationId, userId) {
				common.ApiError(c, common.NewMessage("Only organization admins can create service account keys"))
				return
			}
		} else if _, memberErr := model.GetOrganizationMember(organizationId, userId); memberErr != nil {
			if errors.Is(memberErr, gorm.ErrRecordNotFound) {
				common.ApiError(c, common.NewMessage("You are not a member of this organization"))
				return
			}
			common.ApiError(c, memberErr)
			return
		}
	}
	// 检查用户令牌数量是否已达上限；服务账号令牌使用团队配额而不是个人配额。
	if !request.IsServiceAccount {
		maxTokens := operation_setting.GetMaxUserTokens()
		count, err := model.CountUserTokens(userId)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		if int(count) >= maxTokens {
			common.ApiErrorT(c, "Maximum number of tokens reached ({{max}})", map[string]any{"max": maxTokens})
			return
		}
	}
	if token.Group == "auto" {
		if !setTokenAutoGroups(c, &token, request.AutoGroups.Groups) {
			return
		}
	} else {
		token.CrossGroupRetry = false
		_ = token.SetAutoGroups(nil)
	}
	key, err := common.GenerateKey()
	if err != nil {
		common.ApiErrorT(c, "Failed to generate token")
		common.SysLog(common.LogText("failed to generate token key: %s", err.Error()))
		return
	}
	ownerId := userId
	if request.IsServiceAccount {
		ownerId = 0
	}
	cleanToken := model.Token{
		UserId:             ownerId,
		Name:               token.Name,
		Key:                key,
		CreatedTime:        common.GetTimestamp(),
		AccessedTime:       common.GetTimestamp(),
		ExpiredTime:        token.ExpiredTime,
		RemainQuota:        token.RemainQuota,
		UnlimitedQuota:     token.UnlimitedQuota,
		ModelLimitsEnabled: token.ModelLimitsEnabled,
		ModelLimits:        token.ModelLimits,
		AllowIps:           token.AllowIps,
		Group:              token.Group,
		CrossGroupRetry:    token.CrossGroupRetry,
		AutoGroups:         token.AutoGroups,
		TeamId:             teamId,
		ProjectId:          projectId,
		OrganizationId:     organizationId,
	}
	cleanToken.AllowUserQuotaQuery = !request.IsServiceAccount && (request.AllowUserQuotaQuery == nil || *request.AllowUserQuotaQuery)
	err = cleanToken.Insert()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	params["id"] = cleanToken.Id
	common.SetContextKey(c, constant.ContextKeyTokenAuditSucceeded, true)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
}

func DeleteToken(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	userId := c.GetInt("id")
	token, _, err := getManageableToken(c, id, userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	params := tokenAuditParams(c)
	params["id"], params["name"] = token.Id, token.Name
	err = token.Delete()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.SetContextKey(c, constant.ContextKeyTokenAuditSucceeded, true)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
}

func UpdateToken(c *gin.Context) {
	userId := c.GetInt("id")
	statusOnly := c.Query("status_only")
	request := tokenRequest{}
	err := c.ShouldBindJSON(&request)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	token := request.Token
	params := tokenAuditParams(c)
	if token.Id > 0 {
		params["id"] = token.Id
	}
	if len(token.Name) > 50 {
		common.ApiErrorT(c, "Token name is too long")
		return
	}
	if !token.UnlimitedQuota {
		if token.RemainQuota < 0 {
			common.ApiErrorT(c, "Quota value cannot be negative")
			return
		}
		maxQuotaValue := maxTokenQuota()
		if token.RemainQuota > maxQuotaValue {
			common.ApiErrorT(c, "Quota value exceeds valid range, maximum is {{max}}", map[string]any{"max": logger.FormatQuota(maxQuotaValue)})
			return
		}
	}
	cleanToken, teamManaged, err := getManageableToken(c, token.Id, userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	params["name"] = cleanToken.Name
	if teamManaged {
		// 团队/组织管理员可以启停服务账号令牌，并调整其所属项目；其余字段仍归令牌创建者。
		if statusOnly != "" {
			if token.Status != common.TokenStatusEnabled && token.Status != common.TokenStatusDisabled {
				common.ApiErrorT(c, "Invalid token status")
				return
			}
			if token.Status == common.TokenStatusEnabled {
				if err := tokenEnableBlockedReason(cleanToken); err != nil {
					common.ApiError(c, err)
					return
				}
			}
			previousStatus := cleanToken.Status
			cleanToken.Status = token.Status
			if err := cleanToken.Update(); err != nil {
				common.ApiError(c, err)
				return
			}
			params["from"], params["to"] = previousStatus, cleanToken.Status
			common.SetContextKey(c, constant.ContextKeyTokenAuditSucceeded, true)
			c.JSON(http.StatusOK, gin.H{
				"success": true,
				"message": "",
				"data":    buildMaskedTokenResponse(cleanToken),
			})
			return
		}
		if request.ProjectId == nil || *request.ProjectId == cleanToken.ProjectId {
			common.SetContextKey(c, constant.ContextKeyTokenAuditSucceeded, true)
			c.JSON(http.StatusOK, gin.H{
				"success": true,
				"message": "",
				"data":    buildMaskedTokenResponse(cleanToken),
			})
			return
		}
		if err := validateTokenProject(cleanToken.TeamId, *request.ProjectId); err != nil {
			common.ApiError(c, err)
			return
		}
		cleanToken.ProjectId = *request.ProjectId
		if err := cleanToken.Update(); err != nil {
			common.ApiError(c, err)
			return
		}
		params["changed_fields"] = []string{"project_id"}
		common.SetContextKey(c, constant.ContextKeyTokenAuditSucceeded, true)
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "",
			"data":    buildMaskedTokenResponse(cleanToken),
		})
		return
	}
	previous := *cleanToken
	if token.Status == common.TokenStatusEnabled {
		if err := tokenEnableBlockedReason(cleanToken); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	if statusOnly != "" {
		if token.Status != common.TokenStatusEnabled && token.Status != common.TokenStatusDisabled {
			common.ApiErrorT(c, "Invalid token status")
			return
		}
		cleanToken.Status = token.Status
	} else {
		// If you add more fields, please also update token.Update()
		cleanToken.Name = token.Name
		cleanToken.ExpiredTime = token.ExpiredTime
		cleanToken.RemainQuota = token.RemainQuota
		cleanToken.UnlimitedQuota = token.UnlimitedQuota
		cleanToken.ModelLimitsEnabled = token.ModelLimitsEnabled
		cleanToken.ModelLimits = token.ModelLimits
		cleanToken.AllowIps = token.AllowIps
		if request.AllowUserQuotaQuery != nil {
			cleanToken.AllowUserQuotaQuery = *request.AllowUserQuotaQuery
		}
		cleanToken.Group = token.Group
		cleanToken.CrossGroupRetry = token.CrossGroupRetry
		if token.Group != "auto" {
			cleanToken.CrossGroupRetry = false
			_ = cleanToken.SetAutoGroups(nil)
		} else if request.AutoGroups.Set {
			if !setTokenAutoGroups(c, cleanToken, request.AutoGroups.Groups) {
				return
			}
		}
		if request.TeamId != nil && *request.TeamId != 0 && *request.TeamId != cleanToken.TeamId {
			common.ApiError(c, common.NewMessage("Team cannot be changed after the token is created"))
			return
		}
		if request.OrganizationId != nil && *request.OrganizationId != 0 && *request.OrganizationId != cleanToken.OrganizationId {
			common.ApiError(c, common.NewMessage("Organization cannot be changed after the token is created"))
			return
		}
		if request.ProjectId != nil && *request.ProjectId != cleanToken.ProjectId {
			if err := validateTokenProject(cleanToken.TeamId, *request.ProjectId); err != nil {
				common.ApiError(c, err)
				return
			}
			cleanToken.ProjectId = *request.ProjectId
		}
	}
	err = cleanToken.Update()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	params["name"] = cleanToken.Name
	if statusOnly != "" {
		params["from"], params["to"] = previous.Status, cleanToken.Status
	} else {
		changedFields := []string{}
		for _, field := range []struct {
			name    string
			changed bool
		}{
			{"name", previous.Name != cleanToken.Name},
			{"expired_time", previous.ExpiredTime != cleanToken.ExpiredTime},
			{"remain_quota", previous.RemainQuota != cleanToken.RemainQuota},
			{"unlimited_quota", previous.UnlimitedQuota != cleanToken.UnlimitedQuota},
			{"model_limits_enabled", previous.ModelLimitsEnabled != cleanToken.ModelLimitsEnabled},
			{"model_limits", previous.ModelLimits != cleanToken.ModelLimits},
			{"allow_ips", (previous.AllowIps == nil) != (cleanToken.AllowIps == nil) ||
				(previous.AllowIps != nil && cleanToken.AllowIps != nil && *previous.AllowIps != *cleanToken.AllowIps)},
			{"allow_user_quota_query", previous.AllowUserQuotaQuery != cleanToken.AllowUserQuotaQuery},
			{"group", previous.Group != cleanToken.Group},
			{"cross_group_retry", previous.CrossGroupRetry != cleanToken.CrossGroupRetry},
			{"auto_groups", previous.AutoGroups != cleanToken.AutoGroups},
			{"project_id", previous.ProjectId != cleanToken.ProjectId},
		} {
			if field.changed {
				changedFields = append(changedFields, field.name)
			}
		}
		params["changed_fields"] = changedFields
	}
	common.SetContextKey(c, constant.ContextKeyTokenAuditSucceeded, true)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    buildMaskedTokenResponse(cleanToken),
	})
}

type TokenBatch struct {
	Ids []int `json:"ids"`
}

func DeleteTokenBatch(c *gin.Context) {
	tokenBatch := TokenBatch{}
	if err := c.ShouldBindJSON(&tokenBatch); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	params := tokenBatchAuditParams(c, tokenBatch.Ids)
	if len(tokenBatch.Ids) == 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	userId := c.GetInt("id")
	membership, ok := loadRequestTenantScope(c)
	if !ok {
		return
	}
	count, err := model.BatchDeleteTokens(tokenBatch.Ids, userId, membership)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	params["count"] = count
	common.SetContextKey(c, constant.ContextKeyTokenAuditSucceeded, true)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    count,
	})
}

func GetTokenKeysBatch(c *gin.Context) {
	tokenBatch := TokenBatch{}
	if err := c.ShouldBindJSON(&tokenBatch); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	params := tokenBatchAuditParams(c, tokenBatch.Ids)
	if len(tokenBatch.Ids) == 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if len(tokenBatch.Ids) > 100 {
		common.ApiErrorT(c, "Too many items in batch request, maximum is {{max}}", map[string]any{"max": 100})
		return
	}
	userId := c.GetInt("id")
	membership, ok := loadRequestTenantScope(c)
	if !ok {
		return
	}
	tokens, err := model.GetTokenKeysByIds(tokenBatch.Ids, userId, membership)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	keysMap := make(map[int]string)
	returnedIDs := make([]int, 0, len(tokens))
	for _, t := range tokens {
		keysMap[t.Id] = t.GetFullKey()
		returnedIDs = append(returnedIDs, t.Id)
	}
	params["count"] = len(tokens)
	params["returned_ids"] = returnedIDs
	common.SetContextKey(c, constant.ContextKeyTokenAuditSucceeded, true)
	common.ApiSuccess(c, gin.H{"keys": keysMap})
}
