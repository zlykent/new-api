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
import { describe, expect, test } from 'vitest'

import { parseQuotaFromDollars } from '@/lib/format'

import {
  collectTenantNameIssues,
  collectTenantPolicyIssues,
  getOrganizationFormSchema,
  getProjectFormSchema,
  getTeamFormSchema,
  parseModelLimitMapInput,
  PROJECT_FORM_DEFAULT_VALUES,
  TENANT_POLICY_DEFAULT_VALUES,
  transformOrganizationFormToPayload,
  transformOrganizationToFormDefaults,
  transformPolicyFormToPayload,
  transformPolicyToFormDefaults,
  transformProjectFormToPayload,
  transformProjectToFormDefaults,
  transformTeamFormToPayload,
  transformTeamToFormDefaults,
} from '../lib/tenant-form'
import type { Organization, Project, Team, TenantPolicy } from '../types'

const t = ((key: string) => key) as TFunction

const basePolicy: TenantPolicy = {
  status: 1,
  models: ['gpt-4o'],
  max_budget: -1,
  budget_duration: '',
  spend: 0,
  budget_reset_at: 0,
  rpm_limit: 0,
  tpm_limit: 0,
  model_rpm_limits: {},
  model_tpm_limits: {},
  custom_params: {},
  model_custom_params: {},
  own_model_custom_params: {},
  remark: '',
}

const baseOrganization: Organization = {
  ...basePolicy,
  id: 1,
  name: 'acme',
  display_name: 'Acme',
  created_by: 1,
  created_at: 1,
  updated_at: 1,
}

const baseTeam: Team = {
  ...basePolicy,
  id: 2,
  organization_id: 3,
  name: 'core',
  display_name: 'Core Team',
  team_member_budget: -1,
  created_by: 1,
  created_at: 1,
  updated_at: 1,
}

const baseProject: Project = {
  ...basePolicy,
  id: 4,
  team_id: 2,
  name: 'alpha',
  display_name: 'Alpha',
  model_rpm_limits: { 'gpt-4o': 60 },
  model_tpm_limits: { 'gpt-4o': 60000 },
  created_by: 1,
  created_at: 1,
  updated_at: 1,
}

describe('tenant policy form mapping', () => {
  test('treats a negative budget as unlimited and round-trips a finite budget', () => {
    const unlimited = transformPolicyToFormDefaults({ ...basePolicy })
    expect(unlimited.unlimited_budget).toBe(true)
    expect(unlimited.max_budget_amount).toBe(0)
    expect(transformPolicyFormToPayload(unlimited).max_budget).toBe(-1)

    const quota = parseQuotaFromDollars(12.5)
    const limited = transformPolicyToFormDefaults({
      ...basePolicy,
      max_budget: quota,
      budget_duration: '1d',
      rpm_limit: 30,
      tpm_limit: 5000,
      model_rpm_limits: { 'gpt-4o': 30 },
      model_tpm_limits: { 'gpt-4o': 30000 },
      custom_params: { region: 'us' },
      model_custom_params: { 'gpt-4o': { note: 'custom' } },
    })
    expect(limited.unlimited_budget).toBe(false)
    expect(limited.max_budget_amount).toBeCloseTo(12.5)
    expect(limited.model_rpm_limits).toContain('"gpt-4o": 30')
    expect(limited.model_tpm_limits).toContain('"gpt-4o": 30000')

    const payload = transformPolicyFormToPayload({
      ...limited,
      model_rpm_limits: '{"gpt-4o":20}',
      model_tpm_limits: '{"gpt-4o":20000}',
      custom_params: '{"region":"eu"}',
      model_custom_params: '{"gpt-4o":{"note":"updated"}}',
    })
    expect(payload.max_budget).toBe(quota)
    expect(payload.budget_duration).toBe('1d')
    expect(payload.rpm_limit).toBe(30)
    expect(payload.tpm_limit).toBe(5000)
    expect(payload.model_rpm_limits).toEqual({ 'gpt-4o': 20 })
    expect(payload.model_tpm_limits).toEqual({ 'gpt-4o': 20000 })
    expect(payload.custom_params).toEqual({ region: 'eu' })
    expect(payload.model_custom_params).toEqual({
      'gpt-4o': { note: 'updated' },
    })
  })

  test('reports invalid name, policy, and JSON fields through the shared collectors', () => {
    expect(
      collectTenantNameIssues({ name: '  ', display_name: '' }, t)
    ).toEqual([{ path: 'name', message: 'Name is required' }])
    expect(
      collectTenantNameIssues(
        { name: 'a'.repeat(65), display_name: 'b'.repeat(129) },
        t
      )
    ).toEqual([
      { path: 'name', message: 'Name is too long' },
      { path: 'display_name', message: 'Display name is too long' },
    ])

    const issues = collectTenantPolicyIssues(
      {
        ...TENANT_POLICY_DEFAULT_VALUES,
        unlimited_budget: false,
        max_budget_amount: -1,
        budget_duration: '10x',
        rpm_limit: -1,
        tpm_limit: 1.5,
        model_rpm_limits: '{"gpt-4o":-1}',
        model_tpm_limits: '{"gpt-4o":2.5}',
        custom_params: '[]',
        model_custom_params: '{"gpt-4o":1}',
      },
      t
    )
    expect(issues.map((issue) => issue.path)).toEqual([
      'max_budget_amount',
      'budget_duration',
      'rpm_limit',
      'tpm_limit',
      'model_rpm_limits',
      'model_tpm_limits',
      'custom_params',
      'model_custom_params',
    ])
    expect(issues[0]?.message).toBe('Budget must be zero or greater')
    expect(issues[1]?.message).toBe('Invalid budget duration')
    expect(issues[2]?.message).toBe('Rate limits cannot be negative')
    expect(issues[3]?.message).toBe('Rate limits must be whole numbers')
    expect(issues[4]?.message).toBe('Model limits cannot be negative')
    expect(issues[5]?.message).toBe('Model limits must be whole numbers')
    expect(issues[6]?.message).toBe('Custom params must be a JSON object')
    expect(issues[7]?.message).toBe(
      'Model custom params must be JSON objects keyed by model name'
    )
  })

  test('validates organization forms and trims names in the payload', () => {
    const result = getOrganizationFormSchema(t).safeParse({
      ...transformOrganizationToFormDefaults(baseOrganization),
      name: '  acme  ',
      display_name: ' Acme Org ',
    })
    expect(result.success).toBe(true)

    const payload = transformOrganizationFormToPayload({
      ...transformOrganizationToFormDefaults(baseOrganization),
      name: '  acme  ',
      display_name: ' Acme Org ',
    })
    expect(payload.name).toBe('acme')
    expect(payload.display_name).toBe('Acme Org')

    const invalid = getOrganizationFormSchema(t).safeParse({
      ...transformOrganizationToFormDefaults(baseOrganization),
      name: '',
    })
    expect(invalid.success).toBe(false)
    if (invalid.success) return
    expect(invalid.error.issues[0]?.path).toEqual(['name'])

    const invalidLimits = getOrganizationFormSchema(t).safeParse({
      ...transformOrganizationToFormDefaults(baseOrganization),
      name: 'acme',
      model_rpm_limits: '{"gpt-4o":-1}',
    })
    expect(invalidLimits.success).toBe(false)
    if (invalidLimits.success) return
    expect(invalidLimits.error.issues[0]?.path).toEqual(['model_rpm_limits'])
    expect(invalidLimits.error.issues[0]?.message).toBe(
      'Model limits cannot be negative'
    )
  })

  test('omits organization_id when updating a team but sends it on create', () => {
    const defaults = transformTeamToFormDefaults({
      ...baseTeam,
      team_member_budget: parseQuotaFromDollars(5),
    })
    expect(defaults.organization_id).toBe(3)
    expect(defaults.team_member_unlimited).toBe(false)
    expect(defaults.team_member_budget_amount).toBeCloseTo(5)

    const createPayload = transformTeamFormToPayload(defaults, false)
    expect(createPayload.organization_id).toBe(3)
    expect(createPayload.team_member_budget).toBe(parseQuotaFromDollars(5))

    const updatePayload = transformTeamFormToPayload(defaults, true)
    expect(updatePayload).not.toHaveProperty('organization_id')
    expect(updatePayload.team_member_budget).toBe(parseQuotaFromDollars(5))

    const unlimitedPayload = transformTeamFormToPayload(
      { ...defaults, team_member_unlimited: true },
      true
    )
    expect(unlimitedPayload.team_member_budget).toBe(-1)

    const result = getTeamFormSchema(t).safeParse({
      ...defaults,
      name: ' ',
      display_name: 'Core Team',
    })
    expect(result.success).toBe(false)
    if (result.success) return
    expect(result.error.issues[0]?.path).toEqual(['name'])
  })

  test('validates project team ownership and model rate limits', () => {
    expect(parseModelLimitMapInput('')).toEqual({ value: {}, error: null })
    expect(parseModelLimitMapInput('{"gpt-4o":60}')).toEqual({
      value: { 'gpt-4o': 60 },
      error: null,
    })
    expect(parseModelLimitMapInput('{"gpt-4o":-1}')).toEqual({
      value: null,
      error: 'negative',
    })
    expect(parseModelLimitMapInput('{"gpt-4o":1.5}')).toEqual({
      value: null,
      error: 'integer',
    })
    expect(parseModelLimitMapInput('{"gpt-4o":"60"}')).toEqual({
      value: null,
      error: 'structure',
    })

    const defaults = transformProjectToFormDefaults(baseProject)
    expect(defaults.team_id).toBe(2)
    expect(defaults.model_rpm_limits).toContain('"gpt-4o": 60')
    expect(defaults.model_tpm_limits).toContain('"gpt-4o": 60000')

    const updatePayload = transformProjectFormToPayload(defaults, true)
    expect(updatePayload).not.toHaveProperty('team_id')
    expect(updatePayload.model_rpm_limits).toEqual({ 'gpt-4o': 60 })
    expect(updatePayload.model_tpm_limits).toEqual({ 'gpt-4o': 60000 })

    const createPayload = transformProjectFormToPayload(defaults, false)
    expect(createPayload.team_id).toBe(2)

    const invalid = getProjectFormSchema(t).safeParse({
      ...PROJECT_FORM_DEFAULT_VALUES,
      team_id: 0,
      name: 'alpha',
      model_rpm_limits: '{"gpt-4o":-5}',
      model_tpm_limits: '{"gpt-4o":2.5}',
    })
    expect(invalid.success).toBe(false)
    if (invalid.success) return
    expect(invalid.error.issues.map((issue) => issue.path[0])).toEqual([
      'model_rpm_limits',
      'model_tpm_limits',
      'team_id',
    ])
    expect(invalid.error.issues.map((issue) => issue.message)).toEqual([
      'Model limits cannot be negative',
      'Model limits must be whole numbers',
      'Team is required',
    ])
  })
})
