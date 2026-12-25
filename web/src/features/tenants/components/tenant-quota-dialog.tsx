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
  TenantQuotaAllocatedTarget,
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
  const [submitting, setSubmitting] = useState<
    'topup' | 'allocate' | 'reclaim' | null
  >(null)
  const [detailTargetKey, setDetailTargetKey] = useState<string | null>(null)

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
      const quota = result.data?.quota ?? 0
      const quotaOut = result.data?.quota_out ?? 0
      return {
        maxBudget: result.data?.max_budget ?? -1,
        unlimited: result.data?.unlimited ?? false,
        totalQuota: result.data?.total_quota ?? quota + quotaOut,
        quota,
        quotaOut,
        grants: Array.isArray(result.data?.grants) ? result.data.grants : [],
        allocatedTargets: Array.isArray(result.data?.allocated_targets)
          ? result.data.allocated_targets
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

  const getTargetTypeLabel = (type: string) => {
    if (type === 'team') return t('Team')
    if (type === 'project') return t('Project')
    if (type === 'organization') return t('Organization')
    return t('Member')
  }

  const resolveTargetLabel = (type: string, id: number) => {
    const known = targetLabelMap.get(`${type}:${id}`)
    if (known) return known
    return t('{{type}} #{{id}}', { type: getTargetTypeLabel(type), id })
  }

  const resetForms = () => {
    setActiveTab('received')
    setTopupAmount(0)
    setTopupRemark('')
    setAllocateType(allowedTargetTypes[0])
    setAllocateTargetId(0)
    setAllocateAmount(0)
    setAllocateRemark('')
    setDetailTargetKey(null)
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
    if (!summary?.unlimited && amount > (summary?.quota ?? 0)) {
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

  const handleReclaim = async () => {
    const amount = parseQuotaFromDollars(allocateAmount)
    if (allocateTargetId <= 0) {
      toast.error(t('Select a target'))
      return
    }
    if (amount <= 0) {
      toast.error(t('Enter an amount greater than 0'))
      return
    }
    setSubmitting('reclaim')
    try {
      const result = await reclaimTenantQuota(targetType, targetId, {
        target_type: allocateType,
        target_id: allocateTargetId,
        amount,
        remark: allocateRemark.trim() || undefined,
      })
      if (!result.success) {
        handleServerError(result, t(TENANT_ERROR_MESSAGES.QUOTA_RECLAIM_FAILED))
        return
      }
      toast.success(t(TENANT_SUCCESS_MESSAGES.QUOTA_RECLAIMED))
      setAllocateTargetId(0)
      setAllocateAmount(0)
      setAllocateRemark('')
      await refetchSummary()
      props.onChanged?.()
    } catch (error) {
      handleServerError(error, t(TENANT_ERROR_MESSAGES.QUOTA_RECLAIM_FAILED))
    } finally {
      setSubmitting(null)
    }
  }

  const renderGrantKind = (kind: string) => {
    let label = 'Allocation'
    let variant: 'success' | 'warning' | 'info' = 'info'
    if (kind === 'topup') {
      label = 'Top-up'
      variant = 'success'
    } else if (kind === 'reclaim') {
      label = 'Reclaim'
      variant = 'warning'
    }
    return (
      <StatusBadge
        label={t(label)}
        variant={variant}
        copyable={false}
        className='-ml-1.5'
      />
    )
  }

  const receivedColumns: StaticDataTableColumn<TenantQuotaGrant>[] = [
    {
      id: 'kind',
      header: t('Type'),
      cell: (grant) => renderGrantKind(grant.kind),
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
          {formatQuotaWithCurrency(
            grant.kind === 'reclaim' ? -grant.amount : grant.amount,
            { abbreviate: false }
          )}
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

  const allocatedColumns: StaticDataTableColumn<TenantQuotaAllocatedTarget>[] =
    [
      {
        id: 'type',
        header: t('Type'),
        cell: (target) => (
          <span className='text-sm'>
            {getTargetTypeLabel(target.target_type)}
          </span>
        ),
      },
      {
        id: 'target',
        header: t('Target'),
        cell: (target) => (
          <span className='text-sm'>
            {resolveTargetLabel(target.target_type, target.target_id)}
          </span>
        ),
      },
      {
        id: 'amount',
        header: t('Amount'),
        cell: (target) => (
          <span className='text-sm tabular-nums'>
            {formatQuotaWithCurrency(target.net, { abbreviate: false })}
          </span>
        ),
      },
      {
        id: 'actions',
        header: t('Actions'),
        className: 'w-32 text-right',
        cell: (target) => (
          <div className='flex justify-end'>
            <Button
              variant='outline'
              size='sm'
              onClick={() =>
                setDetailTargetKey(`${target.target_type}:${target.target_id}`)
              }
            >
              {t('View details')}
            </Button>
          </div>
        ),
      },
    ]

  const detailColumns: StaticDataTableColumn<TenantQuotaGrant>[] = [
    {
      id: 'kind',
      header: t('Type'),
      cell: (grant) => renderGrantKind(grant.kind),
    },
    {
      id: 'amount',
      header: t('Amount'),
      cell: (grant) => (
        <span className='text-sm tabular-nums'>
          {formatQuotaWithCurrency(
            grant.kind === 'reclaim' ? -grant.amount : grant.amount,
            { abbreviate: false }
          )}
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

  const grants = summary?.grants ?? []
  const allocatedTargets = summary?.allocatedTargets ?? []
  const detailTarget = detailTargetKey
    ? (allocatedTargets.find(
        (target) =>
          `${target.target_type}:${target.target_id}` === detailTargetKey
      ) ?? null)
    : null
  const showTopup = targetType !== 'project' && !summary?.unlimited

  const formatSummaryQuota = (value: number, unlimited = false) => {
    if (summaryLoading) return t('Loading...')
    if (summaryError) return '-'
    if (unlimited && summary?.unlimited) return t('Unlimited')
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
          <div className='grid gap-3 sm:grid-cols-3'>
            <div className='rounded-lg border p-3'>
              <div className='text-muted-foreground text-xs'>
                {t('Total quota')}
              </div>
              <div className='mt-1 text-lg font-semibold tabular-nums'>
                {formatSummaryQuota(summary?.totalQuota ?? 0, true)}
              </div>
            </div>
            <div className='rounded-lg border p-3'>
              <div className='text-muted-foreground text-xs'>
                {t('Available quota')}
              </div>
              <div className='mt-1 text-lg font-semibold tabular-nums'>
                {formatSummaryQuota(summary?.quota ?? 0, true)}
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
            className={showTopup ? 'grid gap-3 md:grid-cols-2' : 'grid gap-3'}
          >
            {showTopup && (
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
                    'Distribute available quota to targets, or reclaim it from them.'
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
                  {summary?.unlimited
                    ? t('Available: Unlimited')
                    : t('Available: {{amount}}', {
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
              <div className='flex flex-wrap gap-2'>
                <Button
                  size='sm'
                  disabled={submitting !== null}
                  onClick={() => {
                    void handleAllocate()
                  }}
                >
                  {t('Allocate')}
                </Button>
                <Button
                  variant='outline'
                  size='sm'
                  disabled={submitting !== null}
                  onClick={() => {
                    void handleReclaim()
                  }}
                >
                  {t('Reclaim')}
                </Button>
              </div>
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
                data={allocatedTargets}
                getRowKey={(target) =>
                  `${target.target_type}:${target.target_id}`
                }
                empty={summaryLoading ? false : allocatedTargets.length === 0}
                emptyContent={getEmptyContent(t('No quota allocations found'))}
              />
            </TabsContent>
          </Tabs>
        </div>
      </Dialog>
      {detailTarget ? (
        <Dialog
          open
          onOpenChange={(nextOpen) => {
            if (!nextOpen) setDetailTargetKey(null)
          }}
          title={resolveTargetLabel(
            detailTarget.target_type,
            detailTarget.target_id
          )}
          description={t('Allocation and reclaim records for this target.')}
          contentClassName='sm:max-w-3xl'
          footer={
            <Button variant='outline' onClick={() => setDetailTargetKey(null)}>
              {t('Close')}
            </Button>
          }
        >
          <div className='space-y-4'>
            <div className='grid gap-3 sm:grid-cols-3'>
              <div className='rounded-lg border p-3'>
                <div className='text-muted-foreground text-xs'>
                  {t('Allocated')}
                </div>
                <div className='mt-1 text-lg font-semibold tabular-nums'>
                  {formatQuotaWithCurrency(detailTarget.allocated, {
                    abbreviate: false,
                  })}
                </div>
              </div>
              <div className='rounded-lg border p-3'>
                <div className='text-muted-foreground text-xs'>
                  {t('Reclaimed')}
                </div>
                <div className='mt-1 text-lg font-semibold tabular-nums'>
                  {formatQuotaWithCurrency(detailTarget.reclaimed, {
                    abbreviate: false,
                  })}
                </div>
              </div>
              <div className='rounded-lg border p-3'>
                <div className='text-muted-foreground text-xs'>
                  {t('Net allocated')}
                </div>
                <div className='mt-1 text-lg font-semibold tabular-nums'>
                  {formatQuotaWithCurrency(detailTarget.net, {
                    abbreviate: false,
                  })}
                </div>
              </div>
            </div>
            <StaticDataTable
              columns={detailColumns}
              data={detailTarget.grants}
              getRowKey={(grant) => grant.id}
              empty={detailTarget.grants.length === 0}
              emptyContent={t('No quota allocations found')}
            />
          </div>
        </Dialog>
      ) : null}
    </>
  )
}
