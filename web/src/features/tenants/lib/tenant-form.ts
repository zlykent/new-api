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
import type { TFunction } from 'i18next'
import { z } from 'zod'

import { parseQuotaFromDollars, quotaUnitsToDollars } from '@/lib/format'

import type {
  JSONObject,
  ModelLimitMap,
  Organization,
  OrganizationPayload,
  Project,
  ProjectPayload,
  Team,
  TeamPayload,
  TenantPolicy,
  TenantPolicyPayload,
} from '../types'

const BUDGET_DURATION_PATTERN = /^\d+(mo|w|d|h|m|s)$/

export interface TenantPolicyFormValues {
  status: boolean
  models: string[]
  unlimited_budget: boolean
  max_budget_amount: number
  budget_duration: string
  rpm_limit: number
  tpm_limit: number
  model_rpm_limits: string
  model_tpm_limits: string
  custom_params: string
  model_custom_params: string
  remark: string
}

export const TENANT_POLICY_DEFAULT_VALUES: TenantPolicyFormValues = {
  status: true,
  models: [],
  unlimited_budget: true,
  max_budget_amount: 0,
  budget_duration: '',
  rpm_limit: 0,
  tpm_limit: 0,
  model_rpm_limits: '',
  model_tpm_limits: '',
  custom_params: '',
  model_custom_params: '',
  remark: '',
}

export interface TenantFormIssue {
  path: string
  message: string
}

// ============================================================================
// JSON Field Parsing
// ============================================================================

export function parseJsonObjectValue(raw: string): JSONObject | null {
  const trimmed = raw.trim()
  if (!trimmed) return {}
  try {
    const parsed: unknown = JSON.parse(trimmed)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return null
    }
    return parsed as JSONObject
  } catch {
    return null
  }
}

function parseModelCustomParamsValue(raw: string): JSONObject | null {
  const parsed = parseJsonObjectValue(raw)
  if (!parsed) return null
  for (const [modelName, value] of Object.entries(parsed)) {
    if (!modelName.trim()) return null
    if (!value || typeof value !== 'object' || Array.isArray(value)) {
      return null
    }
  }
  return parsed
}

export type ModelLimitParseError = 'structure' | 'integer' | 'negative'

export type ModelLimitParseResult =
  | { value: ModelLimitMap; error: null }
  | { value: null; error: ModelLimitParseError }

export function parseModelLimitMapInput(raw: string): ModelLimitParseResult {
  const parsed = parseJsonObjectValue(raw)
  if (!parsed) return { value: null, error: 'structure' }
  const limits: ModelLimitMap = {}
  for (const [modelName, value] of Object.entries(parsed)) {
    if (
      !modelName.trim() ||
      typeof value !== 'number' ||
      !Number.isFinite(value)
    ) {
      return { value: null, error: 'structure' }
    }
    if (value < 0) return { value: null, error: 'negative' }
    if (!Number.isInteger(value)) return { value: null, error: 'integer' }
    limits[modelName] = value
  }
  return { value: limits, error: null }
}

export function getModelLimitErrorMessage(
  error: ModelLimitParseError,
  t: TFunction
): string {
  if (error === 'negative') return t('Model limits cannot be negative')
  if (error === 'integer') return t('Model limits must be whole numbers')
  return t('Model limits must be JSON objects keyed by model name')
}

function formatJsonObject(value: JSONObject | null | undefined): string {
  if (!value || Object.keys(value).length === 0) return ''
  return JSON.stringify(value, null, 2)
}

// ============================================================================
// Shared Policy Validation
// ============================================================================

export function collectTenantNameIssues(
  data: { name: string; display_name: string },
  t: TFunction
): TenantFormIssue[] {
  const issues: TenantFormIssue[] = []
  const name = data.name.trim()
  if (!name) {
    issues.push({ path: 'name', message: t('Name is required') })
  } else if ([...name].length > 64) {
    issues.push({ path: 'name', message: t('Name is too long') })
  }
  if ([...data.display_name.trim()].length > 128) {
    issues.push({
      path: 'display_name',
      message: t('Display name is too long'),
    })
  }
  return issues
}

export function collectTenantPolicyIssues(
  data: TenantPolicyFormValues,
  t: TFunction
): TenantFormIssue[] {
  const issues: TenantFormIssue[] = []

  if (!data.unlimited_budget && data.max_budget_amount < 0) {
    issues.push({
      path: 'max_budget_amount',
      message: t('Budget must be zero or greater'),
    })
  }

  const duration = data.budget_duration.trim().toLowerCase()
  if (duration && !BUDGET_DURATION_PATTERN.test(duration)) {
    issues.push({
      path: 'budget_duration',
      message: t('Invalid budget duration'),
    })
  }

  if (!Number.isInteger(data.rpm_limit)) {
    issues.push({
      path: 'rpm_limit',
      message: t('Rate limits must be whole numbers'),
    })
  } else if (data.rpm_limit < 0) {
    issues.push({
      path: 'rpm_limit',
      message: t('Rate limits cannot be negative'),
    })
  }

  if (!Number.isInteger(data.tpm_limit)) {
    issues.push({
      path: 'tpm_limit',
      message: t('Rate limits must be whole numbers'),
    })
  } else if (data.tpm_limit < 0) {
    issues.push({
      path: 'tpm_limit',
      message: t('Rate limits cannot be negative'),
    })
  }

  const rpmLimits = parseModelLimitMapInput(data.model_rpm_limits)
  if (rpmLimits.error) {
    issues.push({
      path: 'model_rpm_limits',
      message: getModelLimitErrorMessage(rpmLimits.error, t),
    })
  }

  const tpmLimits = parseModelLimitMapInput(data.model_tpm_limits)
  if (tpmLimits.error) {
    issues.push({
      path: 'model_tpm_limits',
      message: getModelLimitErrorMessage(tpmLimits.error, t),
    })
  }

  if (data.custom_params.trim() && !parseJsonObjectValue(data.custom_params)) {
    issues.push({
      path: 'custom_params',
      message: t('Custom params must be a JSON object'),
    })
  }

  if (
    data.model_custom_params.trim() &&
    !parseModelCustomParamsValue(data.model_custom_params)
  ) {
    issues.push({
      path: 'model_custom_params',
      message: t(
        'Model custom params must be JSON objects keyed by model name'
      ),
    })
  }

  return issues
}

function addIssues(ctx: z.core.$RefinementCtx, issues: TenantFormIssue[]) {
  for (const issue of issues) {
    ctx.addIssue({
      code: 'custom',
      path: [issue.path],
      message: issue.message,
    })
  }
}

const tenantPolicyShape = {
  status: z.boolean(),
  models: z.array(z.string()),
  unlimited_budget: z.boolean(),
  max_budget_amount: z.number(),
  budget_duration: z.string(),
  rpm_limit: z.number(),
  tpm_limit: z.number(),
  model_rpm_limits: z.string(),
  model_tpm_limits: z.string(),
  custom_params: z.string(),
  model_custom_params: z.string(),
  remark: z.string(),
}

// ============================================================================
// Form Transformations
// ============================================================================

export function transformPolicyToFormDefaults(
  policy: TenantPolicy
): TenantPolicyFormValues {
  return {
    status: policy.status === 1,
    models: Array.isArray(policy.models) ? policy.models : [],
    unlimited_budget: policy.max_budget < 0,
    max_budget_amount:
      policy.max_budget < 0 ? 0 : quotaUnitsToDollars(policy.max_budget),
    budget_duration: policy.budget_duration || '',
    rpm_limit: policy.rpm_limit || 0,
    tpm_limit: policy.tpm_limit || 0,
    model_rpm_limits: formatJsonObject(policy.model_rpm_limits),
    model_tpm_limits: formatJsonObject(policy.model_tpm_limits),
    custom_params: formatJsonObject(policy.custom_params),
    model_custom_params: formatJsonObject(policy.model_custom_params),
    remark: policy.remark || '',
  }
}

export function transformPolicyFormToPayload(
  data: TenantPolicyFormValues
): TenantPolicyPayload {
  const rpmLimits = parseModelLimitMapInput(data.model_rpm_limits)
  const tpmLimits = parseModelLimitMapInput(data.model_tpm_limits)
  return {
    status: data.status ? 1 : 0,
    models: data.models,
    max_budget: data.unlimited_budget
      ? -1
      : parseQuotaFromDollars(data.max_budget_amount || 0),
    budget_duration: data.budget_duration.trim().toLowerCase(),
    rpm_limit: Math.trunc(data.rpm_limit || 0),
    tpm_limit: Math.trunc(data.tpm_limit || 0),
    model_rpm_limits: rpmLimits.error ? {} : rpmLimits.value,
    model_tpm_limits: tpmLimits.error ? {} : tpmLimits.value,
    custom_params: parseJsonObjectValue(data.custom_params) ?? {},
    model_custom_params:
      parseModelCustomParamsValue(data.model_custom_params) ?? {},
    remark: data.remark || '',
  }
}

// ============================================================================
// Organization
// ============================================================================

export function getOrganizationFormSchema(t: TFunction) {
  return z
    .object({
      ...tenantPolicyShape,
      name: z.string(),
      display_name: z.string(),
    })
    .superRefine((data, ctx) => {
      addIssues(ctx, [
        ...collectTenantNameIssues(data, t),
        ...collectTenantPolicyIssues(data, t),
      ])
    })
}

export type OrganizationFormValues = z.infer<
  ReturnType<typeof getOrganizationFormSchema>
>

export const ORGANIZATION_FORM_DEFAULT_VALUES: OrganizationFormValues = {
  ...TENANT_POLICY_DEFAULT_VALUES,
  name: '',
  display_name: '',
}

export function transformOrganizationToFormDefaults(
  organization: Organization
): OrganizationFormValues {
  return {
    ...transformPolicyToFormDefaults(organization),
    name: organization.name || '',
    display_name: organization.display_name || '',
  }
}

export function transformOrganizationFormToPayload(
  data: OrganizationFormValues
): OrganizationPayload {
  return {
    name: data.name.trim(),
    display_name: data.display_name.trim(),
    ...transformPolicyFormToPayload(data),
  }
}

// ============================================================================
// Team
// ============================================================================

export function getTeamFormSchema(t: TFunction) {
  return z
    .object({
      ...tenantPolicyShape,
      organization_id: z.number(),
      name: z.string(),
      display_name: z.string(),
      team_member_unlimited: z.boolean(),
      team_member_budget_amount: z.number(),
    })
    .superRefine((data, ctx) => {
      const issues: TenantFormIssue[] = [
        ...collectTenantNameIssues(data, t),
        ...collectTenantPolicyIssues(data, t),
      ]
      if (!data.team_member_unlimited && data.team_member_budget_amount < 0) {
        issues.push({
          path: 'team_member_budget_amount',
          message: t('Budget must be zero or greater'),
        })
      }
      addIssues(ctx, issues)
    })
}

export type TeamFormValues = z.infer<ReturnType<typeof getTeamFormSchema>>

export const TEAM_FORM_DEFAULT_VALUES: TeamFormValues = {
  ...TENANT_POLICY_DEFAULT_VALUES,
  organization_id: 0,
  name: '',
  display_name: '',
  team_member_unlimited: true,
  team_member_budget_amount: 0,
}

export function transformTeamToFormDefaults(team: Team): TeamFormValues {
  return {
    ...transformPolicyToFormDefaults(team),
    organization_id: team.organization_id || 0,
    name: team.name || '',
    display_name: team.display_name || '',
    team_member_unlimited: team.team_member_budget < 0,
    team_member_budget_amount:
      team.team_member_budget < 0
        ? 0
        : quotaUnitsToDollars(team.team_member_budget),
  }
}

export function transformTeamFormToPayload(
  data: TeamFormValues,
  isUpdate: boolean
): TeamPayload {
  const payload: TeamPayload = {
    name: data.name.trim(),
    display_name: data.display_name.trim(),
    team_member_budget: data.team_member_unlimited
      ? -1
      : parseQuotaFromDollars(data.team_member_budget_amount || 0),
    ...transformPolicyFormToPayload(data),
  }
  if (!isUpdate) {
    payload.organization_id = data.organization_id || 0
  }
  return payload
}

// ============================================================================
// Project
// ============================================================================

export function getProjectFormSchema(t: TFunction) {
  return z
    .object({
      ...tenantPolicyShape,
      team_id: z.number(),
      name: z.string(),
      display_name: z.string(),
    })
    .superRefine((data, ctx) => {
      const issues: TenantFormIssue[] = [
        ...collectTenantNameIssues(data, t),
        ...collectTenantPolicyIssues(data, t),
      ]
      if (!data.team_id || data.team_id <= 0) {
        issues.push({ path: 'team_id', message: t('Team is required') })
      }
      addIssues(ctx, issues)
    })
}

export type ProjectFormValues = z.infer<ReturnType<typeof getProjectFormSchema>>

export const PROJECT_FORM_DEFAULT_VALUES: ProjectFormValues = {
  ...TENANT_POLICY_DEFAULT_VALUES,
  team_id: 0,
  name: '',
  display_name: '',
}

export function transformProjectToFormDefaults(
  project: Project
): ProjectFormValues {
  return {
    ...transformPolicyToFormDefaults(project),
    team_id: project.team_id || 0,
    name: project.name || '',
    display_name: project.display_name || '',
  }
}

export function transformProjectFormToPayload(
  data: ProjectFormValues,
  isUpdate: boolean
): ProjectPayload {
  const payload: ProjectPayload = {
    name: data.name.trim(),
    display_name: data.display_name.trim(),
    ...transformPolicyFormToPayload(data),
  }
  if (!isUpdate) {
    payload.team_id = data.team_id
  }
  return payload
}
