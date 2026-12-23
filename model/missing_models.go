package model

// GetMissingModels 返回指定租户管理范围内渠道已启用但缺少模型元数据的模型名称。
func GetMissingModels(membership *TenantScopeMembership) ([]string, error) {
	// 1. 获取管理范围内渠道已启用的模型名（去重）
	var models []string
	if membership == nil || membership.All {
		models = GetEnabledModels()
	} else {
		channels := membership.ApplyManagedScope(DB.Model(&Channel{}).Select("id"))
		if err := DB.Table("abilities").
			Where("enabled = ? AND channel_id IN (?)", true, channels).
			Distinct("model").
			Pluck("model", &models).Error; err != nil {
			return nil, err
		}
	}
	if len(models) == 0 {
		return []string{}, nil
	}

	// 2. 查询管理范围内已有的模型元数据名称
	var existing []string
	if err := membership.ApplyManagedScope(DB.Model(&Model{})).
		Where("model_name IN ?", models).
		Pluck("model_name", &existing).Error; err != nil {
		return nil, err
	}

	existingSet := make(map[string]struct{}, len(existing))
	for _, e := range existing {
		existingSet[e] = struct{}{}
	}

	// 3. 收集缺失模型
	var missing []string
	for _, name := range models {
		if _, ok := existingSet[name]; !ok {
			missing = append(missing, name)
		}
	}
	return missing, nil
}
