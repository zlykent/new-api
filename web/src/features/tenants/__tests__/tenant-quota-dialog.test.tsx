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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { toast } from 'sonner'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import {
  allocateTenantQuota,
  getOrganizationMembers,
  getProjectMembers,
  getProjects,
  getTeamMembers,
  getTeams,
  getTenantQuotaGrants,
  reclaimTenantQuota,
  topupTenantQuota,
} from '../api'
import { TenantQuotaDialog } from '../components/tenant-quota-dialog'
import type {
  OrganizationMemberResponse,
  Project,
  ProjectMemberResponse,
  TeamMemberResponse,
  TeamResponse,
  TenantQuotaGrant,
  TenantQuotaMutationResult,
  TenantQuotaSummary,
} from '../types'

vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>()
  return {
    ...actual,
    allocateTenantQuota: vi.fn(),
    getOrganizationMembers: vi.fn(),
    getProjectMembers: vi.fn(),
    getProjects: vi.fn(),
    getTeamMembers: vi.fn(),
    getTeams: vi.fn(),
    getTenantQuotaGrants: vi.fn(),
    reclaimTenantQuota: vi.fn(),
    topupTenantQuota: vi.fn(),
  }
})

function ok<T>(data: T) {
  return { success: true, message: '', data }
}

const basePolicy = {
  status: 1,
  models: [],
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
  remark: '',
}

function makeTeam(overrides: Partial<TeamResponse> = {}): TeamResponse {
  return {
    ...basePolicy,
    id: 21,
    organization_id: 1,
    name: 'alpha',
    display_name: 'Alpha Team',
    team_member_budget: -1,
    created_by: 1,
    created_at: 1,
    updated_at: 1,
    ...overrides,
  }
}

function makeOrganizationMember(
  overrides: Partial<OrganizationMemberResponse> = {}
): OrganizationMemberResponse {
  return {
    id: 5,
    organization_id: 1,
    user_id: 9,
    role: 'member',
    max_budget: -1,
    spend: 0,
    created_at: 1,
    user: {
      id: 9,
      username: 'bob',
      display_name: 'Bob',
      email: 'bob@example.com',
    },
    ...overrides,
  }
}

function makeProject(overrides: Partial<Project> = {}): Project {
  return {
    ...basePolicy,
    id: 41,
    team_id: 21,
    name: 'web',
    display_name: 'Web App',
    owner_id: 1,
    model_rpm_limits: {},
    model_tpm_limits: {},
    created_by: 1,
    created_at: 1,
    updated_at: 1,
    ...overrides,
  }
}

function makeTeamMember(
  overrides: Partial<TeamMemberResponse> = {}
): TeamMemberResponse {
  return {
    id: 7,
    team_id: 21,
    user_id: 10,
    role: 'user',
    max_budget_in_team: -1,
    spend: 0,
    created_at: 1,
    user: {
      id: 10,
      username: 'carol',
      display_name: 'Carol',
      email: 'carol@example.com',
    },
    ...overrides,
  }
}

function makeProjectMember(
  overrides: Partial<ProjectMemberResponse> = {}
): ProjectMemberResponse {
  return {
    id: 11,
    project_id: 41,
    user_id: 11,
    role: 'member',
    max_budget: -1,
    spend: 0,
    created_at: 1,
    user: {
      id: 11,
      username: 'dave',
      display_name: 'Dave',
      email: 'dave@example.com',
    },
    ...overrides,
  }
}

function makeGrant(
  overrides: Partial<TenantQuotaGrant> = {}
): TenantQuotaGrant {
  return {
    id: 1,
    kind: 'topup',
    source_type: 'system',
    source_id: 0,
    target_type: 'organization',
    target_id: 1,
    amount: 5000000,
    reclaimed: 0,
    created_by: 1,
    created_at: 1700000000,
    remark: '',
    remaining: 5000000,
    ...overrides,
  }
}

const organizationSummary: TenantQuotaSummary = {
  target_type: 'organization',
  target_id: 1,
  quota: 5000000,
  quota_out: 2000000,
  grants: [
    makeGrant({
      id: 100,
      kind: 'topup',
      source_type: 'system',
      source_id: 0,
      target_type: 'organization',
      target_id: 1,
      amount: 6000000,
      reclaimed: 1000000,
      remaining: 5000000,
      remark: 'seed',
    }),
  ],
  out_grants: [
    makeGrant({
      id: 201,
      kind: 'allocation',
      source_type: 'organization',
      source_id: 1,
      target_type: 'team',
      target_id: 21,
      amount: 1500000,
      reclaimed: 500000,
      remaining: 1000000,
      remark: 'team budget',
    }),
    makeGrant({
      id: 202,
      kind: 'allocation',
      source_type: 'organization',
      source_id: 1,
      target_type: 'organization_member',
      target_id: 5,
      amount: 500000,
      reclaimed: 500000,
      remaining: 0,
      remark: 'used by bob',
    }),
    makeGrant({
      id: 203,
      kind: 'topup',
      source_type: 'system',
      source_id: 0,
      target_type: 'organization',
      target_id: 1,
      amount: 250000,
      reclaimed: 0,
      remaining: 250000,
      remark: 'non-allocation',
    }),
  ],
}

const projectSummary: TenantQuotaSummary = {
  target_type: 'project',
  target_id: 41,
  quota: 2000000,
  quota_out: 0,
  grants: [
    makeGrant({
      id: 300,
      kind: 'allocation',
      source_type: 'team',
      source_id: 21,
      target_type: 'project',
      target_id: 41,
      amount: 2000000,
      reclaimed: 0,
      remaining: 2000000,
      remark: 'project budget',
    }),
  ],
  out_grants: [],
}

function makeMutationResult(
  overrides: Partial<TenantQuotaMutationResult> = {}
): TenantQuotaMutationResult {
  return {
    grant: makeGrant(),
    quota: 5000000,
    quota_out: 2000000,
    ...overrides,
  }
}

function renderDialog(
  props: Partial<React.ComponentProps<typeof TenantQuotaDialog>> = {}
) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <TenantQuotaDialog
        open
        onOpenChange={vi.fn()}
        targetType='organization'
        targetId={1}
        targetName='Acme Org'
        {...props}
      />
    </QueryClientProvider>
  )
}

function getInput(id: string): HTMLInputElement {
  const input = document.querySelector<HTMLInputElement>(`#${id}`)
  if (!(input instanceof HTMLInputElement)) {
    throw new Error(`Expected input "${id}"`)
  }
  return input
}

describe('TenantQuotaDialog', () => {
  beforeEach(() => {
    vi.mocked(allocateTenantQuota).mockReset()
    vi.mocked(getOrganizationMembers).mockReset()
    vi.mocked(getProjectMembers).mockReset()
    vi.mocked(getProjects).mockReset()
    vi.mocked(getTeamMembers).mockReset()
    vi.mocked(getTeams).mockReset()
    vi.mocked(getTenantQuotaGrants).mockReset()
    vi.mocked(reclaimTenantQuota).mockReset()
    vi.mocked(topupTenantQuota).mockReset()

    vi.mocked(getTenantQuotaGrants).mockResolvedValue(ok(organizationSummary))
    vi.mocked(getTeams).mockResolvedValue(
      ok({ items: [makeTeam()], total: 1, page: 1, page_size: 100 })
    )
    vi.mocked(getOrganizationMembers).mockResolvedValue(
      ok([makeOrganizationMember()])
    )
    vi.mocked(getProjects).mockResolvedValue(
      ok({ items: [makeProject()], total: 1, page: 1, page_size: 100 })
    )
    vi.mocked(getTeamMembers).mockResolvedValue(ok([makeTeamMember()]))
    vi.mocked(getProjectMembers).mockResolvedValue(ok([makeProjectMember()]))
  })

  it('shows the quota summary and only offers reclaim for open allocation grants', async () => {
    const user = userEvent.setup()
    renderDialog()

    expect(await screen.findByText('Quota management')).toBeVisible()
    expect(screen.getByText('Manage quota for Acme Org.')).toBeVisible()
    expect(screen.getByText('Available quota')).toBeVisible()
    expect(screen.getByText('Allocated quota')).toBeVisible()

    const receivedRow = (await screen.findByText('seed')).closest('tr')
    expect(receivedRow).not.toBeNull()
    expect(within(receivedRow as HTMLElement).getByText('Top-up')).toBeVisible()
    expect(within(receivedRow as HTMLElement).getByText('System')).toBeVisible()
    expect(within(receivedRow as HTMLElement).getByText('$12')).toBeVisible()
    expect(within(receivedRow as HTMLElement).getByText('$10')).toBeVisible()

    await user.click(screen.getByRole('tab', { name: 'Allocated' }))
    const allocationRow = (await screen.findByText('team budget')).closest('tr')
    expect(allocationRow).not.toBeNull()
    expect(
      within(allocationRow as HTMLElement).getByText('Alpha Team')
    ).toBeVisible()
    expect(within(allocationRow as HTMLElement).getByText('$2')).toBeVisible()
    expect(within(allocationRow as HTMLElement).getByText('$1')).toBeVisible()
    expect(screen.getAllByRole('button', { name: 'Reclaim' })).toHaveLength(1)
    expect(screen.getByText('Bob')).toBeVisible()
    expect(screen.getByText('non-allocation')).toBeVisible()
  })

  it('tops up quota after converting from the display currency and refreshes the summary', async () => {
    const user = userEvent.setup()
    const onChanged = vi.fn()
    const successToast = vi.spyOn(toast, 'success')
    const errorToast = vi.spyOn(toast, 'error')
    vi.mocked(topupTenantQuota).mockResolvedValue(ok(makeMutationResult()))

    renderDialog({ onChanged })
    await screen.findByText('seed')

    const amountInput = getInput('tenant-quota-topup-amount')
    const remarkInput = getInput('tenant-quota-topup-remark')
    fireEvent.change(amountInput, { target: { value: '5' } })
    await user.type(remarkInput, 'seed again')
    await user.click(screen.getByRole('button', { name: 'Top up' }))

    await waitFor(() =>
      expect(topupTenantQuota).toHaveBeenCalledWith('organization', 1, {
        amount: 2500000,
        remark: 'seed again',
      })
    )
    await waitFor(() => expect(onChanged).toHaveBeenCalledTimes(1))
    await waitFor(() => expect(getTenantQuotaGrants).toHaveBeenCalledTimes(2))
    expect(successToast).toHaveBeenCalledWith('Quota topped up successfully')
    expect(amountInput).toHaveValue(0)
    expect(remarkInput).toHaveValue('')

    await user.click(screen.getByRole('button', { name: 'Top up' }))
    expect(errorToast).toHaveBeenCalledWith('Enter an amount greater than 0')
    expect(topupTenantQuota).toHaveBeenCalledTimes(1)
  })

  it('allocates quota to a team and to a member record id', async () => {
    const user = userEvent.setup()
    const onChanged = vi.fn()
    const successToast = vi.spyOn(toast, 'success')
    vi.mocked(allocateTenantQuota).mockResolvedValue(
      ok(makeMutationResult({ quota: 4000000, quota_out: 3000000 }))
    )

    renderDialog({ onChanged })
    await screen.findByText('seed')

    await user.click(screen.getByRole('combobox', { name: 'Target' }))
    await user.click(await screen.findByRole('option', { name: 'Alpha Team' }))
    fireEvent.change(getInput('tenant-quota-allocate-amount'), {
      target: { value: '2' },
    })
    await user.type(getInput('tenant-quota-allocate-remark'), 'for team')
    await user.click(screen.getByRole('button', { name: 'Allocate' }))

    await waitFor(() =>
      expect(allocateTenantQuota).toHaveBeenCalledWith('organization', 1, {
        target_type: 'team',
        target_id: 21,
        amount: 1000000,
        remark: 'for team',
      })
    )
    await waitFor(() => expect(onChanged).toHaveBeenCalledTimes(1))
    expect(successToast).toHaveBeenCalledWith('Quota allocated successfully')

    await user.click(screen.getByRole('combobox', { name: 'Target type' }))
    await user.click(await screen.findByRole('option', { name: 'Member' }))
    await user.click(screen.getByRole('combobox', { name: 'Target' }))
    await user.click(await screen.findByRole('option', { name: 'Bob' }))
    fireEvent.change(getInput('tenant-quota-allocate-amount'), {
      target: { value: '1' },
    })
    await user.click(screen.getByRole('button', { name: 'Allocate' }))

    await waitFor(() =>
      expect(allocateTenantQuota).toHaveBeenLastCalledWith('organization', 1, {
        target_type: 'organization_member',
        target_id: 5,
        amount: 500000,
        remark: undefined,
      })
    )
  })

  it('rejects an allocation larger than the available quota without calling the API', async () => {
    const user = userEvent.setup()
    const errorToast = vi.spyOn(toast, 'error')
    renderDialog()
    await screen.findByText('seed')

    await user.click(screen.getByRole('combobox', { name: 'Target' }))
    await user.click(await screen.findByRole('option', { name: 'Alpha Team' }))
    fireEvent.change(getInput('tenant-quota-allocate-amount'), {
      target: { value: '20' },
    })
    await user.click(screen.getByRole('button', { name: 'Allocate' }))

    expect(errorToast).toHaveBeenCalledWith('Insufficient available quota')
    expect(allocateTenantQuota).not.toHaveBeenCalled()
  })

  it('reclaims only the remaining allocation quota and blocks amounts above it', async () => {
    const user = userEvent.setup()
    const onChanged = vi.fn()
    const successToast = vi.spyOn(toast, 'success')
    const errorToast = vi.spyOn(toast, 'error')
    vi.mocked(reclaimTenantQuota).mockResolvedValue(
      ok(makeMutationResult({ quota: 4250000, quota_out: 1250000 }))
    )

    renderDialog({ onChanged })
    await screen.findByText('seed')
    await user.click(screen.getByRole('tab', { name: 'Allocated' }))
    const allocationRow = (await screen.findByText('team budget')).closest('tr')
    expect(allocationRow).not.toBeNull()
    await user.click(
      within(allocationRow as HTMLElement).getByRole('button', {
        name: 'Reclaim',
      })
    )

    const confirmDialog = await screen.findByRole('alertdialog')
    expect(within(confirmDialog).getByText('Reclaim quota')).toBeVisible()
    expect(within(confirmDialog).getByText('Reclaimable: $2')).toBeVisible()
    const amountInput = getInput('tenant-quota-reclaim-amount')
    expect(amountInput).toHaveValue(2)

    fireEvent.change(amountInput, { target: { value: '3' } })
    await user.click(
      within(confirmDialog).getByRole('button', { name: 'Reclaim' })
    )
    expect(errorToast).toHaveBeenCalledWith(
      'Reclaim amount exceeds the remaining allocated quota'
    )
    expect(reclaimTenantQuota).not.toHaveBeenCalled()

    fireEvent.change(amountInput, { target: { value: '1.5' } })
    await user.type(getInput('tenant-quota-reclaim-remark'), 'return')
    await user.click(
      within(confirmDialog).getByRole('button', { name: 'Reclaim' })
    )

    await waitFor(() =>
      expect(reclaimTenantQuota).toHaveBeenCalledWith('organization', 1, {
        grant_id: 201,
        amount: 750000,
        remark: 'return',
      })
    )
    await waitFor(() => expect(onChanged).toHaveBeenCalledTimes(1))
    expect(successToast).toHaveBeenCalledWith('Quota reclaimed successfully')
    await waitFor(() =>
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    )
  })

  it('hides top-up for projects and allocates to project members', async () => {
    const user = userEvent.setup()
    const successToast = vi.spyOn(toast, 'success')
    vi.mocked(getTenantQuotaGrants).mockResolvedValue(ok(projectSummary))
    vi.mocked(allocateTenantQuota).mockResolvedValue(
      ok(makeMutationResult({ quota: 1500000, quota_out: 500000 }))
    )

    renderDialog({
      targetType: 'project',
      targetId: 41,
      targetName: 'Web App',
      parentName: 'Alpha Team',
    })

    expect(await screen.findByText('project budget')).toBeVisible()
    expect(screen.getByText('Alpha Team')).toBeVisible()
    expect(screen.queryByText('Top up quota')).not.toBeInTheDocument()

    await user.click(screen.getByRole('combobox', { name: 'Target' }))
    await user.click(await screen.findByRole('option', { name: 'Dave' }))
    fireEvent.change(getInput('tenant-quota-allocate-amount'), {
      target: { value: '1' },
    })
    await user.click(screen.getByRole('button', { name: 'Allocate' }))

    await waitFor(() =>
      expect(allocateTenantQuota).toHaveBeenCalledWith('project', 41, {
        target_type: 'project_member',
        target_id: 11,
        amount: 500000,
        remark: undefined,
      })
    )
    expect(successToast).toHaveBeenCalledWith('Quota allocated successfully')
  })

  it('shows a load error when quota grants cannot be fetched', async () => {
    vi.mocked(getTenantQuotaGrants).mockResolvedValue({
      success: false,
      message: 'load failed',
    })

    renderDialog()

    expect(await screen.findByText('Failed to load quota')).toBeVisible()
    expect(screen.getAllByText('-').length).toBeGreaterThanOrEqual(2)
  })
})
