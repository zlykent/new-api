/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import {
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
} from '@tanstack/react-query'
import { t } from 'i18next'
import { useCallback } from 'react'

import { pluginExpressionsEqual } from '@/features/pricing/lib/plugin-pricing'
import type {
  BillingUsageSchema,
  BillingUsageExample,
} from '@/features/pricing/types'
import {
  normalizeOwnerId,
  normalizeResourceScope,
  RESOURCE_SCOPE,
} from '@/features/tenants/lib/resource-scope'
import { useTenantScopeManageChecker } from '@/features/tenants/lib/resource-scope-options'
import type { ResourceScopeType } from '@/features/tenants/types'
import { api } from '@/lib/api'
import { ROLE } from '@/lib/roles'
import { createServerError } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import {
  PRICING_KEYS,
  pricingValuesByModel,
  type PricingOptions,
  type PricingValues,
  type CacheWriteMode,
  type LegacyBillingDetails,
} from './pricing'

export type ModelPricingDescription = {
  billing_details?: LegacyBillingDetails
  effective: PricingValues
  cache_write_mode?: CacheWriteMode
}

export type ModelPricingPluginVariant = {
  plugin_key: string
  plugin_name: string
  icon?: string
  usage_schema: BillingUsageSchema
  usage_examples?: BillingUsageExample[]
  configured: string
  effective: string
  compatible: boolean
  // The plugin also relays the model: a model-level price prices its tasks
  // only per call or with u().
  relay?: boolean
  stale?: boolean
}

export type ModelPricingEntry = ModelPricingDescription & {
  plugin_variants?: ModelPricingPluginVariant[]
  model_name: string
  version: string
  configured: PricingValues
  usage_schema?: BillingUsageSchema
}

export type ModelPricingConfig = {
  entries: ModelPricingEntry[]
  options: PricingOptions
  empty_version: string
}
export type ModelPricingChange = {
  model_name: string
  expected_version: string
  pricing: PricingValues
  reset?: boolean
}

export type ModelPricingConversion = Partial<ModelPricingDescription> & {
  expression?: string
  unsupported_reason?: string
}

// 模型定价按归属范围隔离：公共归属由超级管理员维护，
// 组织、团队、项目归属由对应管理者维护。
export type ModelPricingScope = {
  ownerScope?: string | null
  ownerId?: number | null
}
export type NormalizedModelPricingScope = {
  ownerScope: ResourceScopeType
  ownerId: number
}

export function normalizeModelPricingScope(
  scope?: ModelPricingScope | null
): NormalizedModelPricingScope {
  const ownerScope = normalizeResourceScope(scope?.ownerScope)
  return { ownerScope, ownerId: normalizeOwnerId(ownerScope, scope?.ownerId) }
}

export function modelPricingScopeKey(scope?: ModelPricingScope | null): string {
  const normalized = normalizeModelPricingScope(scope)
  if (normalized.ownerScope === RESOURCE_SCOPE.PUBLIC) return 'public'
  return `${normalized.ownerScope}:${normalized.ownerId}`
}

// 公共归属沿用旧接口且不附加归属字段，租户归属请求新的按范围定价接口。
function scopedPricingFields(
  scope?: ModelPricingScope | null
): { owner_scope: string; owner_id: number } | null {
  const normalized = normalizeModelPricingScope(scope)
  if (normalized.ownerScope === RESOURCE_SCOPE.PUBLIC) return null
  return {
    owner_scope: normalized.ownerScope,
    owner_id: normalized.ownerId,
  }
}

export function modelPricingQueryKey(
  names: string[] = [],
  scope?: ModelPricingScope | null
) {
  return [
    'model-pricing-config',
    modelPricingScopeKey(scope),
    ...names,
  ] as const
}

export async function previewModelPricingConversion(
  request: {
    model_name: string
    pricing: PricingValues
  },
  scope?: ModelPricingScope | null
): Promise<ModelPricingConversion> {
  const scoped = scopedPricingFields(scope)
  const response = await api.post(
    scoped
      ? '/api/models/pricing/convert'
      : '/api/option/model_pricing/convert',
    scoped ? { ...scoped, ...request } : request
  )
  if (!response.data.success) {
    throw createServerError(
      response.data,
      t('Failed to prepare pricing conversion')
    )
  }
  return response.data.data
}

export async function previewModelPricing(
  request: {
    model_name: string
    pricing: PricingValues
  },
  scope?: ModelPricingScope | null
): Promise<{
  effective: PricingValues
  cacheWriteMode?: CacheWriteMode
  billingDetails?: LegacyBillingDetails
}> {
  const scoped = scopedPricingFields(scope)
  const response = await api.post(
    scoped
      ? '/api/models/pricing/preview'
      : '/api/option/model_pricing/preview',
    scoped ? { ...scoped, ...request } : request
  )
  if (!response.data.success) {
    throw createServerError(response.data, t('Failed to load model pricing'))
  }
  return {
    effective: response.data.data.effective,
    cacheWriteMode: response.data.data.cache_write_mode,
    billingDetails: response.data.data.billing_details,
  }
}

// 仅超级管理员可维护公共模型的内置定价。
export function useCanEditModelPricing() {
  return useAuthStore((state) => state.auth.user?.role === ROLE.SUPER_ADMIN)
}

// useModelPricingAccess 返回判定当前用户是否可维护指定归属模型定价的函数：
// 公共归属仅超级管理员可维护，组织、团队、项目归属由对应管理者维护。
export function useModelPricingAccess(): (
  scope?: ModelPricingScope | null
) => boolean {
  const isRoot = useCanEditModelPricing()
  const canManageTenantScope = useTenantScopeManageChecker()
  return useCallback(
    (scope?: ModelPricingScope | null) => {
      const normalized = normalizeModelPricingScope(scope)
      if (normalized.ownerScope === RESOURCE_SCOPE.PUBLIC) return isRoot
      if (normalized.ownerId <= 0) return false
      return canManageTenantScope(normalized.ownerScope, normalized.ownerId)
    },
    [isRoot, canManageTenantScope]
  )
}

export async function getModelPricing(
  names: string[] = [],
  scope?: ModelPricingScope | null
): Promise<ModelPricingConfig> {
  const params = new URLSearchParams()
  const scoped = scopedPricingFields(scope)
  if (scoped) {
    params.append('owner_scope', scoped.owner_scope)
    params.append('owner_id', String(scoped.owner_id))
  }
  for (const name of names) params.append('model', name)
  const res = await api.get(
    scoped ? '/api/models/pricing' : '/api/option/model_pricing',
    { params }
  )
  if (!res.data.success) {
    throw createServerError(res.data, t('Failed to load model pricing'))
  }
  return res.data.data
}

export function useModelPricing(
  names: string[] = [],
  enabled = true,
  scope?: ModelPricingScope | null
) {
  const canManage = useModelPricingAccess()
  return useQuery({
    queryKey: modelPricingQueryKey(names, scope),
    queryFn: () => getModelPricing(names, scope),
    enabled: enabled && canManage(scope),
    refetchOnWindowFocus: false,
  })
}

export async function invalidateModelPricing(client: QueryClient) {
  await Promise.all([
    client.invalidateQueries({ queryKey: ['model-pricing-config'] }),
    client.invalidateQueries({ queryKey: ['model-pricing-preview'] }),
    client.invalidateQueries({ queryKey: ['system-options'] }),
    client.invalidateQueries({ queryKey: ['pricing'] }),
    client.invalidateQueries({ queryKey: ['models'] }),
  ])
}

export async function saveModelPricing(
  changes: ModelPricingChange[],
  scope?: ModelPricingScope | null
) {
  if (!changes.length) return
  const scoped = scopedPricingFields(scope)
  const res = await api.patch(
    scoped ? '/api/models/pricing' : '/api/option/model_pricing',
    scoped ? { ...scoped, changes } : { changes }
  )
  if (!res.data.success) {
    throw createServerError(res.data, t('Failed to save model pricing'))
  }
}

export function useSaveModelPricing(scope?: ModelPricingScope | null) {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (changes: ModelPricingChange[]) =>
      saveModelPricing(changes, scope),
    onSuccess: () => invalidateModelPricing(client),
  })
}

// Only dirty model fields are applied to stored configuration. Display-only
// built-in expressions for other models never become administrator overrides.
export function buildPricingChanges(
  snapshot: ModelPricingConfig,
  before: PricingOptions,
  after: PricingOptions
): ModelPricingChange[] {
  const previous = pricingValuesByModel(before)
  const next = pricingValuesByModel(after)
  const entries = new Map(
    snapshot.entries.map((entry) => [entry.model_name, entry])
  )
  const changes: ModelPricingChange[] = []
  for (const name of new Set([...previous.keys(), ...next.keys()])) {
    const oldValues = previous.get(name) ?? {}
    const newValues = next.get(name) ?? {}
    const dirty = PRICING_KEYS.filter((key) =>
      key === 'billing_setting.plugin_billing_expr'
        ? !pluginExpressionsEqual(oldValues[key], newValues[key])
        : oldValues[key] !== newValues[key]
    )
    if (!dirty.length) continue
    const entry = entries.get(name)
    const pricing = { ...entry?.configured }
    for (const key of dirty) {
      delete pricing[key]
      if (newValues[key] !== undefined) {
        Object.assign(pricing, { [key]: newValues[key] })
      }
    }
    if (newValues['billing_setting.billing_mode'] === 'tiered_expr') {
      pricing['billing_setting.billing_mode'] = 'tiered_expr'
      pricing['billing_setting.billing_expr'] =
        newValues['billing_setting.billing_expr']
    }
    changes.push({
      model_name: name,
      expected_version: entry?.version ?? snapshot.empty_version,
      pricing,
    })
  }
  return changes
}
