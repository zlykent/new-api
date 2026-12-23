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
import { useQuery } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  StaticDataTable,
  type StaticDataTableColumn,
} from '@/components/data-table'
import { Dialog } from '@/components/dialog'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { Input } from '@/components/ui/input'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { formatQuotaWithCurrency, getCurrencyLabel } from '@/lib/currency'
import {
  formatTimestampToDate,
  getEditableQuotaStep,
  parseQuotaFromDollars,
  quotaUnitsToDollars,
} from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { createServerError } from '@/lib/server-error-message'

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
import { TENANT_ERROR_MESSAGES, TENANT_SUCCESS_MESSAGES } from '../constants'
import { fetchAllPages } from '../lib/fetch-all-pages'
import { getTenantDisplayName, getTenantUserLabel } from '../lib/tenant-display'
import type {
  TenantQuotaAccountType,
  TenantQuotaGrant,
  TenantQuotaTargetType,
} from '../types'

// 额度只能沿组织 → 团队/成员、团队 → 项目/成员、项目 → 成员的方向逐级分配。
const ALLOCATABLE_TARGET_TYPES: Record<
  TenantQuotaAccountType,
  readonly [TenantQuotaTargetType, ...TenantQuotaTargetType[]]
> = {
  organization: ['team', 'organization_member'],
  team: ['project', 'team_member'],
  project: ['project_member'],
}

type QuotaTargetOption = { value: number; label: string }
type QuotaTargetOptions = Partial<Record<string, QuotaTargetOption[]>>

async function loadQuotaTargetOptions(
  t: TFunction,
  targetType: TenantQuotaAccountType,
  targetId: number
): Promise<QuotaTargetOptions> {
  if (targetType === 'organization') {
    const [teamsResult, membersResult] = await Promise.all([
      fetchAllPages((p) =>
        getTeams({ organization_id: targetId, page_size: 100, p })
      ),
      getOrganizationMembers(targetId),
    ])
    if (!teamsResult.success) {
      throw createServerError(
        teamsResult,
        t(TENANT_ERROR_MESSAGES.TEAMS_LOAD_FAILED)
      )
    }
    if (!membersResult.success) {
      throw createServerError(
        membersResult,
        t(TENANT_ERROR_MESSAGES.ORGANIZATION_MEMBERS_LOAD_FAILED)
      )
    }
    const teams = Array.isArray(teamsResult.data?.items)
      ? teamsResult.data.items
      : []
    const members = Array.isArray(membersResult.data) ? membersResult.data : []
    return {
      team: teams.map((team) => ({
        value: team.id,
        label: getTenantDisplayName(team),
      })),
      organization_member: members.map((member) => ({
        value: member.id,
        label: getTenantUserLabel(member.user, member.user_id),
      })),
    }
  }
  if (targetType === 'team') {
    const [projectsResult, membersResult] = await Promise.all([
      fetchAllPages((p) =>
        getProjects({ team_id: targetId, page_size: 100, p })
      ),
      getTeamMembers(targetId),
    ])
    if (!projectsResult.success) {
      throw createServerError(
        projectsResult,
        t(TENANT_ERROR_MESSAGES.PROJECTS_LOAD_FAILED)
      )
    }
    if (!membersResult.success) {
      throw createServerError(
        membersResult,
        t(TENANT_ERROR_MESSAGES.TEAM_MEMBERS_LOAD_FAILED)
      )
    }
    const projects = Array.isArray(projectsResult.data?.items)
      ? projectsResult.data.items
      : []
    const members = Array.isArray(membersResult.data) ? membersResult.data : []
    return {
      project: projects.map((project) => ({
        value: project.id,
        label: getTenantDisplayName(project),
      })),
      team_member: members.map((member) => ({
        value: member.id,
        label: getTenantUserLabel(member.user, member.user_id),
      })),
    }
  }
  const membersResult = await getProjectMembers(targetId)
  if (!membersResult.success) {
    throw createServerError(
      membersResult,
      t(TENANT_ERROR_MESSAGES.PROJECT_MEMBERS_LOAD_FAILED)
    )
  }
  const members = Array.isArray(membersResult.data) ? membersResult.data : []
  return {
    project_member: members.map((member) => ({
      value: member.id,
      label: getTenantUserLabel(member.user, member.user_id),
    })),
  }
}

type TenantQuotaDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  targetType: TenantQuotaAccountType
  targetId: number
  targetName: string
  parentName?: string
  onChanged?: () => void
}

export function TenantQuotaDialog(props: TenantQuotaDialogProps) {
  const { t } = useTranslation()
  const targetType = props.targetType
  const targetId = props.targetId
  const allowedTargetTypes = ALLOCATABLE_TARGET_TYPES[targetType]
  const quotaStep = getEditableQuotaStep()
  const currencyLabel = getCurrencyLabel()

  const [activeTab, setActiveTab] = useState('received')
  const [topupAmount, setTopupAmount] = useState(0)
  const [topupRemark, setTopupRemark] = useState('')
  const [allocateType, setAllocateType] = useState<TenantQuotaTargetType>(
    allowedTargetTypes[0]
  )
  const [allocateTargetId, setAllocateTargetId] = useState(0)
  const [allocateAmount, setAllocateAmount] = useState(0)
  const [allocateRemark, setAllocateRemark] = useState('')
  const [reclaimTarget, setReclaimTarget] = useState<TenantQuotaGrant | null>(
    null
  )
  const [reclaimAmount, setReclaimAmount] = useState(0)
  const [reclaimRemark, setReclaimRemark] = useState('')
  const [submitting, setSubmitting] = useState<
    'topup' | 'allocate' | 'reclaim' | null
  >(null)

  const {
    data: summary,
    isLoading: summaryLoading,
    isError: summaryError,
    refetch: refetchSummary,
  } = useQuery({
    queryKey: ['tenant-quota-grants', targetType, targetId],
    queryFn: async () => {
      const result = await getTenantQuotaGrants(targetType, targetId)
      if (!result.success) {
        throw createServerError(
          result,
          t(TENANT_ERROR_MESSAGES.QUOTA_LOAD_FAILED)
        )
      }
      return {
        quota: result.data?.quota ?? 0,
        quotaOut: result.data?.quota_out ?? 0,
        grants: Array.isArray(result.data?.grants) ? result.data.grants : [],
        outGrants: Array.isArray(result.data?.out_grants)
          ? result.data.out_grants
          : [],
      }
    },
    enabled: props.open && targetId > 0,
    staleTime: 0,
  })

  const { data: targetOptions } = useQuery({
    queryKey: ['tenant-quota-targets', targetType, targetId],
    queryFn: () => loadQuotaTargetOptions(t, targetType, targetId),
    enabled: props.open && targetId > 0,
    staleTime: 0,
  })

  const targetTypeOptions = useMemo(
    () =>
      allowedTargetTypes.map((type) => {
        if (type === 'team') return { value: type, label: t('Team') }
        if (type === 'project') return { value: type, label: t('Project') }
        return { value: type, label: t('Member') }
      }),
    [allowedTargetTypes, t]
  )

  const allocateTargetOptions = useMemo(
    () =>
      (targetOptions?.[allocateType] ?? []).map((option) => ({
        value: String(option.value),
        label: option.label,
      })),
    [allocateType, targetOptions]
  )

  const targetLabelMap = useMemo(() => {
    const labels = new Map<string, string>()
    for (const [type, options] of Object.entries(targetOptions ?? {})) {
      for (const option of options ?? []) {
        labels.set(`${type}:${option.value}`, option.label)
      }
    }
    return labels
  }, [targetOptions])

  const resolveGrantSource = (grant: TenantQuotaGrant) => {
    if (grant.kind === 'topup' || grant.source_type === 'system') {
      return t('System')
    }
    if (props.parentName) return props.parentName
    if (grant.source_type === 'organization') {
      return t('Organization #{{id}}', { id: grant.source_id })
    }
    if (grant.source_type === 'team') {
      return t('Team #{{id}}', { id: grant.source_id })
    }
    return t('Project #{{id}}', { id: grant.source_id })
  }

  const resolveGrantTarget = (grant: TenantQuotaGrant) => {
    const known = targetLabelMap.get(`${grant.target_type}:${grant.target_id}`)
    if (known) return known
    let typeLabel = t('Project')
    if (grant.target_type === 'team') {
      typeLabel = t('Team')
    } else if (grant.target_type === 'organization') {
      typeLabel = t('Organization')
    } else if (
      grant.target_type === 'organization_member' ||
      grant.target_type === 'team_member' ||
      grant.target_type === 'project_member'
    ) {
      typeLabel = t('Member')
    }
    return t('{{type}} #{{id}}', { type: typeLabel, id: grant.target_id })
  }

  const resetForms = () => {
    setActiveTab('received')
    setTopupAmount(0)
    setTopupRemark('')
    setAllocateType(allowedTargetTypes[0])
    setAllocateTargetId(0)
    setAllocateAmount(0)
    setAllocateRemark('')
    setReclaimTarget(null)
    setReclaimAmount(0)
    setReclaimRemark('')
  }

  const handleOpenChange = (nextOpen: boolean) => {
    if (!nextOpen) resetForms()
    props.onOpenChange(nextOpen)
  }

  const handleTopup = async () => {
    if (targetType === 'project') return
    const amount = parseQuotaFromDollars(topupAmount)
    if (amount <= 0) {
      toast.error(t('Enter an amount greater than 0'))
      return
    }
    setSubmitting('topup')
    try {
      const result = await topupTenantQuota(targetType, targetId, {
        amount,
        remark: topupRemark.trim() || undefined,
      })
      if (!result.success) {
        handleServerError(result, t(TENANT_ERROR_MESSAGES.QUOTA_TOPUP_FAILED))
        return
      }
      toast.success(t(TENANT_SUCCESS_MESSAGES.QUOTA_TOPPED_UP))
      setTopupAmount(0)
      setTopupRemark('')
      await refetchSummary()
      props.onChanged?.()
    } catch (error) {
      handleServerError(error, t(TENANT_ERROR_MESSAGES.QUOTA_TOPUP_FAILED))
    } finally {
      setSubmitting(null)
    }
  }

  const handleAllocate = async () => {
    const amount = parseQuotaFromDollars(allocateAmount)
    if (allocateTargetId <= 0) {
      toast.error(t('Select a target'))
      return
    }
    if (amount <= 0) {
      toast.error(t('Enter an amount greater than 0'))
      return
    }
    if (amount > (summary?.quota ?? 0)) {
      toast.error(t('Insufficient available quota'))
      return
    }
    setSubmitting('allocate')
    try {
      const result = await allocateTenantQuota(targetType, targetId, {
        target_type: allocateType,
        target_id: allocateTargetId,
        amount,
        remark: allocateRemark.trim() || undefined,
      })
      if (!result.success) {
        handleServerError(
          result,
          t(TENANT_ERROR_MESSAGES.QUOTA_ALLOCATE_FAILED)
        )
        return
      }
      toast.success(t(TENANT_SUCCESS_MESSAGES.QUOTA_ALLOCATED))
      setAllocateTargetId(0)
      setAllocateAmount(0)
      setAllocateRemark('')
      await refetchSummary()
      props.onChanged?.()
    } catch (error) {
      handleServerError(error, t(TENANT_ERROR_MESSAGES.QUOTA_ALLOCATE_FAILED))
    } finally {
      setSubmitting(null)
    }
  }

  const openReclaim = (grant: TenantQuotaGrant) => {
    setReclaimTarget(grant)
    setReclaimAmount(quotaUnitsToDollars(grant.remaining))
    setReclaimRemark('')
  }

  const handleReclaim = async () => {
    if (!reclaimTarget || reclaimTarget.kind !== 'allocation') return
    const amount = parseQuotaFromDollars(reclaimAmount)
    if (amount <= 0) {
      toast.error(t('Enter an amount greater than 0'))
      return
    }
    if (amount > reclaimTarget.remaining) {
      toast.error(t('Reclaim amount exceeds the remaining allocated quota'))
      return
    }
    setSubmitting('reclaim')
    try {
      const result = await reclaimTenantQuota(targetType, targetId, {
        grant_id: reclaimTarget.id,
        amount,
        remark: reclaimRemark.trim() || undefined,
      })
      if (!result.success) {
        handleServerError(result, t(TENANT_ERROR_MESSAGES.QUOTA_RECLAIM_FAILED))
        return
      }
      toast.success(t(TENANT_SUCCESS_MESSAGES.QUOTA_RECLAIMED))
      setReclaimTarget(null)
      await refetchSummary()
      props.onChanged?.()
    } catch (error) {
      handleServerError(error, t(TENANT_ERROR_MESSAGES.QUOTA_RECLAIM_FAILED))
    } finally {
      setSubmitting(null)
    }
  }

  const receivedColumns: StaticDataTableColumn<TenantQuotaGrant>[] = [
    {
      id: 'kind',
      header: t('Type'),
      cell: (grant) => (
        <StatusBadge
          label={t(grant.kind === 'topup' ? 'Top-up' : 'Allocation')}
          variant={grant.kind === 'topup' ? 'success' : 'info'}
          copyable={false}
          className='-ml-1.5'
        />
      ),
    },
    {
      id: 'source',
      header: t('Source'),
      cell: (grant) => (
        <span className='text-sm'>{resolveGrantSource(grant)}</span>
      ),
    },
    {
      id: 'amount',
      header: t('Amount'),
      cell: (grant) => (
        <span className='text-sm tabular-nums'>
          {formatQuotaWithCurrency(grant.amount, { abbreviate: false })}
        </span>
      ),
    },
    {
      id: 'reclaimed',
      header: t('Reclaimed'),
      cell: (grant) => (
        <span className='text-sm tabular-nums'>
          {formatQuotaWithCurrency(grant.reclaimed, { abbreviate: false })}
        </span>
      ),
    },
    {
      id: 'remaining',
      header: t('Remaining'),
      cell: (grant) => (
        <span className='text-sm tabular-nums'>
          {formatQuotaWithCurrency(grant.remaining, { abbreviate: false })}
        </span>
      ),
    },
    {
      id: 'created_at',
      header: t('Time'),
      cell: (grant) => (
        <span className='text-muted-foreground text-xs tabular-nums'>
          {formatTimestampToDate(grant.created_at)}
        </span>
      ),
    },
    {
      id: 'remark',
      header: t('Remark'),
      cell: (grant) => (
        <span className='text-muted-foreground text-xs'>
          {grant.remark || '-'}
        </span>
      ),
    },
  ]

  const allocatedColumns: StaticDataTableColumn<TenantQuotaGrant>[] = [
    {
      id: 'target',
      header: t('Target'),
      cell: (grant) => (
        <span className='text-sm'>{resolveGrantTarget(grant)}</span>
      ),
    },
    {
      id: 'amount',
      header: t('Amount'),
      cell: (grant) => (
        <span className='text-sm tabular-nums'>
          {formatQuotaWithCurrency(grant.amount, { abbreviate: false })}
        </span>
      ),
    },
    {
      id: 'reclaimed',
      header: t('Reclaimed'),
      cell: (grant) => (
        <span className='text-sm tabular-nums'>
          {formatQuotaWithCurrency(grant.reclaimed, { abbreviate: false })}
        </span>
      ),
    },
    {
      id: 'remaining',
      header: t('Remaining'),
      cell: (grant) => (
        <span className='text-sm tabular-nums'>
          {formatQuotaWithCurrency(grant.remaining, { abbreviate: false })}
        </span>
      ),
    },
    {
      id: 'created_at',
      header: t('Time'),
      cell: (grant) => (
        <span className='text-muted-foreground text-xs tabular-nums'>
          {formatTimestampToDate(grant.created_at)}
        </span>
      ),
    },
    {
      id: 'remark',
      header: t('Remark'),
      cell: (grant) => (
        <span className='text-muted-foreground text-xs'>
          {grant.remark || '-'}
        </span>
      ),
    },
    {
      id: 'actions',
      header: '',
      className: 'w-24 text-right',
      cell: (grant) => {
        if (grant.kind !== 'allocation' || grant.remaining <= 0) {
          return <span className='text-muted-foreground text-sm'>-</span>
        }
        return (
          <Button
            variant='outline'
            size='sm'
            onClick={() => openReclaim(grant)}
          >
            {t('Reclaim')}
          </Button>
        )
      },
    },
  ]

  const grants = summary?.grants ?? []
  const outGrants = summary?.outGrants ?? []

  const formatSummaryQuota = (value: number) => {
    if (summaryLoading) return t('Loading...')
    if (summaryError) return '-'
    return formatQuotaWithCurrency(value, { abbreviate: false })
  }

  const getEmptyContent = (emptyText: string) => {
    if (summaryError) return t(TENANT_ERROR_MESSAGES.QUOTA_LOAD_FAILED)
    if (summaryLoading) return t('Loading...')
    return emptyText
  }

  return (
    <>
      <Dialog
        open={props.open}
        onOpenChange={handleOpenChange}
        title={t('Quota management')}
        description={t('Manage quota for {{name}}.', {
          name: props.targetName,
        })}
        contentClassName='sm:max-w-5xl'
        footer={
          <Button variant='outline' onClick={() => handleOpenChange(false)}>
            {t('Close')}
          </Button>
        }
      >
        <div className='space-y-4'>
          <div className='grid gap-3 sm:grid-cols-2'>
            <div className='rounded-lg border p-3'>
              <div className='text-muted-foreground text-xs'>
                {t('Available quota')}
              </div>
              <div className='mt-1 text-lg font-semibold tabular-nums'>
                {formatSummaryQuota(summary?.quota ?? 0)}
              </div>
            </div>
            <div className='rounded-lg border p-3'>
              <div className='text-muted-foreground text-xs'>
                {t('Allocated quota')}
              </div>
              <div className='mt-1 text-lg font-semibold tabular-nums'>
                {formatSummaryQuota(summary?.quotaOut ?? 0)}
              </div>
            </div>
          </div>

          <div
            className={
              targetType === 'project'
                ? 'grid gap-3'
                : 'grid gap-3 md:grid-cols-2'
            }
          >
            {targetType !== 'project' && (
              <div className='space-y-3 rounded-lg border p-4'>
                <div className='space-y-1'>
                  <h3 className='text-sm font-medium'>{t('Top up quota')}</h3>
                  <p className='text-muted-foreground text-xs'>
                    {t('Add quota to the available pool of {{name}}.', {
                      name: props.targetName,
                    })}
                  </p>
                </div>
                <div className='space-y-1'>
                  <label
                    htmlFor='tenant-quota-topup-amount'
                    className='text-sm font-medium'
                  >
                    {t('Amount ({{currency}})', { currency: currencyLabel })}
                  </label>
                  <Input
                    id='tenant-quota-topup-amount'
                    type='number'
                    min='0'
                    step={quotaStep}
                    value={topupAmount}
                    onChange={(event) =>
                      setTopupAmount(Number.parseFloat(event.target.value) || 0)
                    }
                  />
                </div>
                <div className='space-y-1'>
                  <label
                    htmlFor='tenant-quota-topup-remark'
                    className='text-sm font-medium'
                  >
                    {t('Remark')}
                  </label>
                  <Input
                    id='tenant-quota-topup-remark'
                    maxLength={255}
                    placeholder={t('Optional')}
                    value={topupRemark}
                    onChange={(event) => setTopupRemark(event.target.value)}
                  />
                </div>
                <Button
                  size='sm'
                  disabled={submitting !== null}
                  onClick={() => {
                    void handleTopup()
                  }}
                >
                  {t('Top up')}
                </Button>
              </div>
            )}

            <div className='space-y-3 rounded-lg border p-4'>
              <div className='space-y-1'>
                <h3 className='text-sm font-medium'>{t('Allocate quota')}</h3>
                <p className='text-muted-foreground text-xs'>
                  {t(
                    'Distribute available quota to targets within this scope.'
                  )}
                </p>
              </div>
              <div className='space-y-1'>
                <label
                  htmlFor='tenant-quota-allocate-type'
                  className='text-sm font-medium'
                >
                  {t('Target type')}
                </label>
                <Combobox
                  id='tenant-quota-allocate-type'
                  options={targetTypeOptions}
                  value={allocateType}
                  onValueChange={(value: string | null) => {
                    const nextType = allowedTargetTypes.find(
                      (type) => type === value
                    )
                    if (!nextType) return
                    setAllocateType(nextType)
                    setAllocateTargetId(0)
                  }}
                  aria-label={t('Target type')}
                />
              </div>
              <div className='space-y-1'>
                <label
                  htmlFor='tenant-quota-allocate-target'
                  className='text-sm font-medium'
                >
                  {t('Target')}
                </label>
                <Combobox
                  id='tenant-quota-allocate-target'
                  options={allocateTargetOptions}
                  value={allocateTargetId > 0 ? String(allocateTargetId) : ''}
                  onValueChange={(value) =>
                    setAllocateTargetId(Number(value) || 0)
                  }
                  placeholder={t('Select a target')}
                  emptyText={t('No options available')}
                  aria-label={t('Target')}
                />
              </div>
              <div className='space-y-1'>
                <label
                  htmlFor='tenant-quota-allocate-amount'
                  className='text-sm font-medium'
                >
                  {t('Amount ({{currency}})', { currency: currencyLabel })}
                </label>
                <Input
                  id='tenant-quota-allocate-amount'
                  type='number'
                  min='0'
                  step={quotaStep}
                  value={allocateAmount}
                  onChange={(event) =>
                    setAllocateAmount(
                      Number.parseFloat(event.target.value) || 0
                    )
                  }
                />
                <p className='text-muted-foreground text-xs'>
                  {t('Available: {{amount}}', {
                    amount: formatQuotaWithCurrency(summary?.quota ?? 0, {
                      abbreviate: false,
                    }),
                  })}
                </p>
              </div>
              <div className='space-y-1'>
                <label
                  htmlFor='tenant-quota-allocate-remark'
                  className='text-sm font-medium'
                >
                  {t('Remark')}
                </label>
                <Input
                  id='tenant-quota-allocate-remark'
                  maxLength={255}
                  placeholder={t('Optional')}
                  value={allocateRemark}
                  onChange={(event) => setAllocateRemark(event.target.value)}
                />
              </div>
              <Button
                size='sm'
                disabled={submitting !== null}
                onClick={() => {
                  void handleAllocate()
                }}
              >
                {t('Allocate')}
              </Button>
            </div>
          </div>

          <Tabs value={activeTab} onValueChange={setActiveTab}>
            <TabsList variant='line'>
              <TabsTrigger value='received'>{t('Received')}</TabsTrigger>
              <TabsTrigger value='allocated'>{t('Allocated')}</TabsTrigger>
            </TabsList>
            <TabsContent value='received'>
              <StaticDataTable
                columns={receivedColumns}
                data={grants}
                getRowKey={(grant) => grant.id}
                empty={summaryLoading ? false : grants.length === 0}
                emptyContent={getEmptyContent(t('No quota grants found'))}
              />
            </TabsContent>
            <TabsContent value='allocated'>
              <StaticDataTable
                columns={allocatedColumns}
                data={outGrants}
                getRowKey={(grant) => grant.id}
                empty={summaryLoading ? false : outGrants.length === 0}
                emptyContent={getEmptyContent(t('No quota allocations found'))}
              />
            </TabsContent>
          </Tabs>
        </div>
      </Dialog>

      <ConfirmDialog
        className='sm:max-w-md'
        open={!!reclaimTarget}
        onOpenChange={(open) => {
          if (!open && submitting !== 'reclaim') setReclaimTarget(null)
        }}
        title={t('Reclaim quota')}
        desc={t(
          'Only the remaining allocated quota can be reclaimed. Consumed quota is not recoverable and personal balances are never touched.'
        )}
        confirmText={t('Reclaim')}
        isLoading={submitting === 'reclaim'}
        handleConfirm={() => {
          void handleReclaim()
        }}
      >
        <div className='space-y-3'>
          <p className='text-muted-foreground text-xs'>
            {reclaimTarget
              ? t('Reclaimable: {{amount}}', {
                  amount: formatQuotaWithCurrency(reclaimTarget.remaining, {
                    abbreviate: false,
                  }),
                })
              : null}
          </p>
          <div className='space-y-1'>
            <label
              htmlFor='tenant-quota-reclaim-amount'
              className='text-sm font-medium'
            >
              {t('Amount ({{currency}})', { currency: currencyLabel })}
            </label>
            <Input
              id='tenant-quota-reclaim-amount'
              type='number'
              min='0'
              step={quotaStep}
              value={reclaimAmount}
              onChange={(event) =>
                setReclaimAmount(Number.parseFloat(event.target.value) || 0)
              }
            />
          </div>
          <div className='space-y-1'>
            <label
              htmlFor='tenant-quota-reclaim-remark'
              className='text-sm font-medium'
            >
              {t('Remark')}
            </label>
            <Input
              id='tenant-quota-reclaim-remark'
              maxLength={255}
              placeholder={t('Optional')}
              value={reclaimRemark}
              onChange={(event) => setReclaimRemark(event.target.value)}
            />
          </div>
        </div>
      </ConfirmDialog>
    </>
  )
}
