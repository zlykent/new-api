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
  TenantQuotaAllocatedTarget,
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
  own_model_custom_params: {},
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
    created_by: 1,
    created_at: 1700000000,
    remark: '',
    ...overrides,
  }
}

function makeAllocatedTarget(
  overrides: Partial<TenantQuotaAllocatedTarget> = {}
): TenantQuotaAllocatedTarget {
  return {
    target_type: 'team',
    target_id: 21,
    allocated: 1500000,
    reclaimed: 0,
    net: 1500000,
    grants: [],
    ...overrides,
  }
}

const organizationSummary: TenantQuotaSummary = {
  target_type: 'organization',
  target_id: 1,
  max_budget: 7000000,
  unlimited: false,
  total_quota: 7000000,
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
      remark: 'seed',
    }),
    makeGrant({
      id: 101,
      kind: 'allocation',
      source_type: 'system',
      source_id: 0,
      target_type: 'organization',
      target_id: 1,
      amount: 2000000,
      remark: 'system budget',
    }),
  ],
  allocated_targets: [
    makeAllocatedTarget({
      target_type: 'team',
      target_id: 21,
      allocated: 1500000,
      reclaimed: 250000,
      net: 1250000,
      grants: [
        makeGrant({
          id: 203,
          kind: 'reclaim',
          source_type: 'organization',
          source_id: 1,
          target_type: 'team',
          target_id: 21,
          amount: 250000,
          remark: 'team refund',
        }),
        makeGrant({
          id: 201,
          kind: 'allocation',
          source_type: 'organization',
          source_id: 1,
          target_type: 'team',
          target_id: 21,
          amount: 1500000,
          remark: 'team budget',
        }),
      ],
    }),
    makeAllocatedTarget({
      target_type: 'organization_member',
      target_id: 5,
      allocated: 500000,
      reclaimed: 0,
      net: 500000,
      grants: [
        makeGrant({
          id: 202,
          kind: 'allocation',
          source_type: 'organization',
          source_id: 1,
          target_type: 'organization_member',
          target_id: 5,
          amount: 500000,
          remark: 'used by bob',
        }),
      ],
    }),
  ],
}

const projectSummary: TenantQuotaSummary = {
  target_type: 'project',
  target_id: 41,
  max_budget: 2000000,
  unlimited: false,
  total_quota: 2000000,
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
      remark: 'project budget',
    }),
  ],
  allocated_targets: [],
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

  it('aggregates allocations per target and shows the operation details for a target', async () => {
    const user = userEvent.setup()
    renderDialog()

    expect(await screen.findByText('Quota management')).toBeVisible()
    expect(screen.getByText('Manage quota for Acme Org.')).toBeVisible()
    expect(screen.getByText('Total quota')).toBeVisible()
    expect(screen.getByText('Available quota')).toBeVisible()
    expect(screen.getByText('Allocated quota')).toBeVisible()
    expect(screen.queryByText('Reclaimed')).not.toBeInTheDocument()
    expect(screen.queryByText('Remaining')).not.toBeInTheDocument()

    const receivedRow = (await screen.findByText('seed')).closest('tr')
    expect(receivedRow).not.toBeNull()

    const totalCard = screen.getByText('Total quota').parentElement
    const availableCard = screen.getByText('Available quota').parentElement
    const allocatedCard = screen.getByText('Allocated quota').parentElement
    expect(totalCard).not.toBeNull()
    expect(availableCard).not.toBeNull()
    expect(allocatedCard).not.toBeNull()
    expect(within(totalCard as HTMLElement).getByText('$14')).toBeVisible()
    expect(within(availableCard as HTMLElement).getByText('$10')).toBeVisible()
    expect(within(allocatedCard as HTMLElement).getByText('$4')).toBeVisible()

    expect(within(receivedRow as HTMLElement).getByText('Top-up')).toBeVisible()
    expect(within(receivedRow as HTMLElement).getByText('System')).toBeVisible()
    expect(within(receivedRow as HTMLElement).getByText('$12')).toBeVisible()
    expect(
      within(receivedRow as HTMLElement).queryByText('$10')
    ).not.toBeInTheDocument()

    const budgetRow = (await screen.findByText('system budget')).closest('tr')
    expect(budgetRow).not.toBeNull()
    expect(
      within(budgetRow as HTMLElement).getByText('Allocation')
    ).toBeVisible()
    expect(within(budgetRow as HTMLElement).getByText('System')).toBeVisible()
    expect(within(budgetRow as HTMLElement).getByText('$4')).toBeVisible()

    await user.click(screen.getByRole('tab', { name: 'Allocated' }))

    expect(screen.queryByText('team budget')).not.toBeInTheDocument()
    expect(screen.queryByText('team refund')).not.toBeInTheDocument()
    expect(screen.queryByText('used by bob')).not.toBeInTheDocument()

    const teamRow = (await screen.findByText('Alpha Team')).closest('tr')
    expect(teamRow).not.toBeNull()
    expect(within(teamRow as HTMLElement).getByText('Team')).toBeVisible()
    expect(within(teamRow as HTMLElement).getByText('$2.5')).toBeVisible()

    const memberRow = screen.getByText('Bob').closest('tr')
    expect(memberRow).not.toBeNull()
    expect(within(memberRow as HTMLElement).getByText('Member')).toBeVisible()
    expect(within(memberRow as HTMLElement).getByText('$1')).toBeVisible()

    await user.click(
      within(teamRow as HTMLElement).getByRole('button', {
        name: 'View details',
      })
    )

    const detailDescription = await screen.findByText(
      'Allocation and reclaim records for this target.'
    )
    expect(detailDescription).toBeVisible()
    const detailDialog = detailDescription.closest(
      '[data-slot="dialog-content"]'
    ) as HTMLElement | null
    expect(detailDialog).not.toBeNull()
    const detail = detailDialog as HTMLElement

    const allocatedDetailCard =
      within(detail).getByText('Allocated').parentElement
    const reclaimedDetailCard =
      within(detail).getByText('Reclaimed').parentElement
    const netDetailCard =
      within(detail).getByText('Net allocated').parentElement
    expect(allocatedDetailCard).not.toBeNull()
    expect(reclaimedDetailCard).not.toBeNull()
    expect(netDetailCard).not.toBeNull()
    expect(
      within(allocatedDetailCard as HTMLElement).getByText('$3')
    ).toBeVisible()
    expect(
      within(reclaimedDetailCard as HTMLElement).getByText('$0.5')
    ).toBeVisible()
    expect(within(netDetailCard as HTMLElement).getByText('$2.5')).toBeVisible()

    const refundRow = within(detail).getByText('team refund').closest('tr')
    expect(refundRow).not.toBeNull()
    expect(within(refundRow as HTMLElement).getByText('Reclaim')).toBeVisible()
    expect(within(refundRow as HTMLElement).getByText('-$0.5')).toBeVisible()

    const detailBudgetRow = within(detail)
      .getByText('team budget')
      .closest('tr')
    expect(detailBudgetRow).not.toBeNull()
    expect(
      within(detailBudgetRow as HTMLElement).getByText('Allocation')
    ).toBeVisible()
    expect(within(detailBudgetRow as HTMLElement).getByText('$3')).toBeVisible()

    const detailFooter = detail.querySelector(
      '[data-slot="dialog-footer"]'
    ) as HTMLElement | null
    expect(detailFooter).not.toBeNull()
    await user.click(
      within(detailFooter as HTMLElement).getByRole('button', {
        name: 'Close',
      })
    )
    await waitFor(() =>
      expect(
        screen.queryByText('Allocation and reclaim records for this target.')
      ).not.toBeInTheDocument()
    )
    expect(screen.getByText('Quota management')).toBeVisible()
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

  it('allows allocating beyond a negative balance when the budget is unlimited', async () => {
    const user = userEvent.setup()
    const onChanged = vi.fn()
    const successToast = vi.spyOn(toast, 'success')
    const errorToast = vi.spyOn(toast, 'error')
    vi.mocked(getTenantQuotaGrants).mockResolvedValue(
      ok({
        ...organizationSummary,
        max_budget: -1,
        unlimited: true,
        total_quota: 0,
        quota: -1000000,
        quota_out: 3000000,
        grants: [],
      })
    )
    vi.mocked(allocateTenantQuota).mockResolvedValue(
      ok(makeMutationResult({ quota: -4000000, quota_out: 6000000 }))
    )

    renderDialog({ onChanged })
    expect(await screen.findByText('Available: Unlimited')).toBeVisible()
    expect(screen.queryByText('Top up quota')).not.toBeInTheDocument()

    const totalCard = screen.getByText('Total quota').parentElement
    const availableCard = screen.getByText('Available quota').parentElement
    const allocatedCard = screen.getByText('Allocated quota').parentElement
    expect(totalCard).not.toBeNull()
    expect(availableCard).not.toBeNull()
    expect(allocatedCard).not.toBeNull()
    expect(
      within(totalCard as HTMLElement).getByText('Unlimited')
    ).toBeVisible()
    expect(
      within(availableCard as HTMLElement).getByText('Unlimited')
    ).toBeVisible()
    expect(within(allocatedCard as HTMLElement).getByText('$6')).toBeVisible()

    await user.click(screen.getByRole('combobox', { name: 'Target' }))
    await user.click(await screen.findByRole('option', { name: 'Alpha Team' }))
    fireEvent.change(getInput('tenant-quota-allocate-amount'), {
      target: { value: '6' },
    })
    await user.click(screen.getByRole('button', { name: 'Allocate' }))

    await waitFor(() =>
      expect(allocateTenantQuota).toHaveBeenCalledWith('organization', 1, {
        target_type: 'team',
        target_id: 21,
        amount: 3000000,
        remark: undefined,
      })
    )
    await waitFor(() => expect(onChanged).toHaveBeenCalledTimes(1))
    expect(successToast).toHaveBeenCalledWith('Quota allocated successfully')
    expect(errorToast).not.toHaveBeenCalled()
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

  it('reclaims quota from the selected target as an independent operation', async () => {
    const user = userEvent.setup()
    const onChanged = vi.fn()
    const successToast = vi.spyOn(toast, 'success')
    const errorToast = vi.spyOn(toast, 'error')
    vi.mocked(reclaimTenantQuota).mockResolvedValue(
      ok(makeMutationResult({ quota: 4250000, quota_out: 1250000 }))
    )

    renderDialog({ onChanged })
    await screen.findByText('seed')

    await user.click(screen.getByRole('button', { name: 'Reclaim' }))
    expect(errorToast).toHaveBeenCalledWith('Select a target')
    expect(reclaimTenantQuota).not.toHaveBeenCalled()

    await user.click(screen.getByRole('combobox', { name: 'Target' }))
    await user.click(await screen.findByRole('option', { name: 'Alpha Team' }))
    await user.click(screen.getByRole('button', { name: 'Reclaim' }))
    expect(errorToast).toHaveBeenCalledWith('Enter an amount greater than 0')
    expect(reclaimTenantQuota).not.toHaveBeenCalled()

    fireEvent.change(getInput('tenant-quota-allocate-amount'), {
      target: { value: '1.5' },
    })
    await user.type(getInput('tenant-quota-allocate-remark'), 'return')
    await user.click(screen.getByRole('button', { name: 'Reclaim' }))

    await waitFor(() =>
      expect(reclaimTenantQuota).toHaveBeenCalledWith('organization', 1, {
        target_type: 'team',
        target_id: 21,
        amount: 750000,
        remark: 'return',
      })
    )
    await waitFor(() => expect(onChanged).toHaveBeenCalledTimes(1))
    expect(successToast).toHaveBeenCalledWith('Quota reclaimed successfully')
    expect(getInput('tenant-quota-allocate-amount')).toHaveValue(0)
    expect(getInput('tenant-quota-allocate-remark')).toHaveValue('')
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
    expect(screen.getAllByText('-')).toHaveLength(3)
  })
})
