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
import type { ColumnDef, ColumnFiltersState } from '@tanstack/react-table'
import type { TFunction } from 'i18next'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import {
  forwardRef,
  useCallback,
  useImperativeHandle,
  useMemo,
  useState,
} from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  DataTablePage,
  StaticDataTable,
  type StaticDataTableColumn,
  useDataTable,
} from '@/components/data-table'
import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { formatQuotaWithCurrency, getCurrencyLabel } from '@/lib/currency'
import {
  getEditableQuotaStep,
  parseQuotaFromDollars,
  quotaUnitsToDollars,
} from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { createServerError } from '@/lib/server-error-message'

import {
  addOrganizationMember,
  deleteOrganizationMember,
  getOrganizationMembers,
  updateOrganizationMember,
} from '../api'
import {
  getOrganizationRoleLabel,
  getOrganizationRoleOptions,
  ORGANIZATION_ROLE,
  TENANT_ERROR_MESSAGES,
  TENANT_SUCCESS_MESSAGES,
} from '../constants'
import { getTenantUserLabel } from '../lib/tenant-display'
import type { OrganizationMemberResponse, TenantUserBrief } from '../types'
import { TenantUserPicker } from './tenant-user-picker'

type OrganizationMembersManagerProps = {
  organizationId: number
  onChanged?: () => void
  /** `page` 使用整页列表表格；`embedded` 保留弹窗内的紧凑布局。 */
  variant?: 'page' | 'embedded'
}

export type OrganizationMembersManagerHandle = {
  openCreate: () => void
}

type MemberColumnHandlers = {
  onEdit: (member: OrganizationMemberResponse) => void
  onRemove: (member: OrganizationMemberResponse) => void
}

// 必须使用稳定引用：每次渲染传入新的 [] 会让过滤后的行模型反复重算并触发分页自动重置，形成渲染死循环。
const EMPTY_COLUMN_FILTERS: ColumnFiltersState = []

// buildOrganizationMemberColumns 同时生成弹窗内的静态表格列与整页的标准表格列，保证两处单元格渲染一致。
function buildOrganizationMemberColumns(
  t: TFunction,
  handlers: MemberColumnHandlers
): {
  staticColumns: StaticDataTableColumn<OrganizationMemberResponse>[]
  tableColumns: ColumnDef<OrganizationMemberResponse>[]
} {
  const renderUser = (member: OrganizationMemberResponse) => (
    <div className='flex min-w-0 flex-col'>
      <span className='truncate font-medium'>
        {getTenantUserLabel(member.user, member.user_id)}
      </span>
      <span className='text-muted-foreground truncate text-xs'>
        {member.user?.email ||
          member.user?.username ||
          t('User ID: {{id}}', { id: member.user_id })}
      </span>
    </div>
  )
  const renderRole = (member: OrganizationMemberResponse) => (
    <span className='text-sm'>{getOrganizationRoleLabel(member.role, t)}</span>
  )
  const renderMaxBudget = (member: OrganizationMemberResponse) => {
    const maxBudget = member.max_budget ?? -1
    return maxBudget < 0 ? (
      <span className='text-muted-foreground text-sm'>{t('Unlimited')}</span>
    ) : (
      <span className='text-sm tabular-nums'>
        {formatQuotaWithCurrency(maxBudget, { abbreviate: false })}
      </span>
    )
  }
  const renderSpend = (member: OrganizationMemberResponse) => (
    <span className='text-sm tabular-nums'>
      {formatQuotaWithCurrency(member.spend ?? 0, { abbreviate: false })}
    </span>
  )
  const renderActions = (member: OrganizationMemberResponse) => (
    <div className='flex justify-end gap-1'>
      <Button
        variant='ghost'
        size='icon-sm'
        aria-label={t('Edit')}
        onClick={() => handlers.onEdit(member)}
      >
        <Pencil />
      </Button>
      <Button
        variant='ghost'
        size='icon-sm'
        aria-label={t('Remove member')}
        onClick={() => handlers.onRemove(member)}
      >
        <Trash2 />
      </Button>
    </div>
  )

  return {
    staticColumns: [
      { id: 'user', header: t('User'), cell: renderUser },
      { id: 'role', header: t('Role'), cell: renderRole },
      { id: 'max_budget', header: t('Max budget'), cell: renderMaxBudget },
      { id: 'spend', header: t('Spend'), cell: renderSpend },
      {
        id: 'actions',
        header: '',
        className: 'w-24 text-right',
        cell: renderActions,
      },
    ],
    tableColumns: [
      {
        id: 'user',
        accessorFn: (member) =>
          [
            getTenantUserLabel(member.user, member.user_id),
            member.user?.email,
            member.user?.username,
          ]
            .filter(Boolean)
            .join(' '),
        header: t('User'),
        meta: { mobileTitle: true },
        cell: ({ row }) => renderUser(row.original),
        size: 260,
      },
      {
        id: 'role',
        accessorFn: (member) => getOrganizationRoleLabel(member.role, t),
        header: t('Role'),
        cell: ({ row }) => renderRole(row.original),
        size: 140,
      },
      {
        id: 'max_budget',
        accessorFn: (member) => {
          const maxBudget = member.max_budget ?? -1
          return maxBudget < 0
            ? t('Unlimited')
            : formatQuotaWithCurrency(maxBudget, { abbreviate: false })
        },
        header: t('Max budget'),
        cell: ({ row }) => renderMaxBudget(row.original),
        size: 180,
      },
      {
        id: 'spend',
        accessorFn: (member) =>
          formatQuotaWithCurrency(member.spend ?? 0, { abbreviate: false }),
        header: t('Spend'),
        cell: ({ row }) => renderSpend(row.original),
        size: 140,
      },
      {
        id: 'actions',
        header: () => t('Actions'),
        meta: { pinned: 'right' as const },
        cell: ({ row }) => renderActions(row.original),
      },
    ],
  }
}

// OrganizationMembersManager 管理组织成员、角色与成员额度，可在管理页面与弹窗中复用。
export const OrganizationMembersManager = forwardRef<
  OrganizationMembersManagerHandle,
  OrganizationMembersManagerProps
>(function OrganizationMembersManager(props, ref) {
  const { t } = useTranslation()
  const organizationId = props.organizationId
  const isPage = props.variant === 'page'
  const [formOpen, setFormOpen] = useState(false)
  const [editingUserId, setEditingUserId] = useState<number | null>(null)
  const [selectedUser, setSelectedUser] = useState<TenantUserBrief | null>(null)
  const [role, setRole] = useState<string>(ORGANIZATION_ROLE.MEMBER)
  const [unlimitedBudget, setUnlimitedBudget] = useState(true)
  const [budgetAmount, setBudgetAmount] = useState(0)
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [removeTarget, setRemoveTarget] =
    useState<OrganizationMemberResponse | null>(null)
  const [isRemoving, setIsRemoving] = useState(false)
  const [globalFilter, setGlobalFilter] = useState('')

  const roleOptions = getOrganizationRoleOptions(t)
  const quotaStep = getEditableQuotaStep()
  const currencyLabel = getCurrencyLabel()

  const {
    data: membersData,
    isLoading,
    isFetching,
    refetch,
  } = useQuery({
    queryKey: ['organization-members', organizationId],
    queryFn: async () => {
      const result = await getOrganizationMembers(organizationId)
      if (!result.success) {
        throw createServerError(
          result,
          t(TENANT_ERROR_MESSAGES.ORGANIZATION_MEMBERS_LOAD_FAILED)
        )
      }
      return Array.isArray(result.data) ? result.data : []
    },
    enabled: organizationId > 0,
    staleTime: 0,
  })
  const members = membersData ?? []

  const resetForm = useCallback(() => {
    setEditingUserId(null)
    setSelectedUser(null)
    setRole(ORGANIZATION_ROLE.MEMBER)
    setUnlimitedBudget(true)
    setBudgetAmount(0)
  }, [])

  const openCreate = useCallback(() => {
    resetForm()
    setFormOpen(true)
  }, [resetForm])

  useImperativeHandle(ref, () => ({ openCreate }), [openCreate])

  const handleFormOpenChange = (nextOpen: boolean) => {
    if (!nextOpen) resetForm()
    setFormOpen(nextOpen)
  }

  const startEdit = useCallback((member: OrganizationMemberResponse) => {
    setEditingUserId(member.user_id)
    setSelectedUser(
      member.user ?? {
        id: member.user_id,
        username: '',
        display_name: '',
        email: '',
      }
    )
    setRole(
      member.role === ORGANIZATION_ROLE.ADMIN
        ? ORGANIZATION_ROLE.ADMIN
        : ORGANIZATION_ROLE.MEMBER
    )
    const maxBudget = member.max_budget ?? -1
    setUnlimitedBudget(maxBudget < 0)
    setBudgetAmount(maxBudget < 0 ? 0 : quotaUnitsToDollars(maxBudget))
    setFormOpen(true)
  }, [])

  const handleSubmit = async () => {
    if (!organizationId) return
    const maxBudget = unlimitedBudget
      ? -1
      : parseQuotaFromDollars(budgetAmount || 0)

    if (editingUserId) {
      setIsSubmitting(true)
      try {
        const result = await updateOrganizationMember(
          organizationId,
          editingUserId,
          { role, max_budget: maxBudget }
        )
        if (result.success) {
          toast.success(t(TENANT_SUCCESS_MESSAGES.ORGANIZATION_MEMBER_UPDATED))
          resetForm()
          setFormOpen(false)
          await refetch()
          props.onChanged?.()
        } else {
          handleServerError(
            result,
            t(TENANT_ERROR_MESSAGES.ORGANIZATION_MEMBER_UPDATE_FAILED)
          )
        }
      } catch (error) {
        handleServerError(error, t(TENANT_ERROR_MESSAGES.UNEXPECTED))
      } finally {
        setIsSubmitting(false)
      }
      return
    }

    if (!selectedUser) return
    setIsSubmitting(true)
    try {
      const result = await addOrganizationMember(organizationId, {
        user_id: selectedUser.id,
        role,
        max_budget: maxBudget,
      })
      if (result.success) {
        toast.success(t(TENANT_SUCCESS_MESSAGES.ORGANIZATION_MEMBER_ADDED))
        resetForm()
        setFormOpen(false)
        await refetch()
        props.onChanged?.()
      } else {
        handleServerError(
          result,
          t(TENANT_ERROR_MESSAGES.ORGANIZATION_MEMBER_ADD_FAILED)
        )
      }
    } catch (error) {
      handleServerError(error, t(TENANT_ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setIsSubmitting(false)
    }
  }

  const handleRemove = async () => {
    if (!organizationId || !removeTarget) return
    setIsRemoving(true)
    try {
      const result = await deleteOrganizationMember(
        organizationId,
        removeTarget.user_id
      )
      if (result.success) {
        toast.success(t(TENANT_SUCCESS_MESSAGES.ORGANIZATION_MEMBER_REMOVED))
        setRemoveTarget(null)
        if (editingUserId === removeTarget.user_id) {
          resetForm()
          setFormOpen(false)
        }
        await refetch()
        props.onChanged?.()
      } else {
        handleServerError(
          result,
          t(TENANT_ERROR_MESSAGES.ORGANIZATION_MEMBER_REMOVE_FAILED)
        )
      }
    } catch (error) {
      handleServerError(error, t(TENANT_ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setIsRemoving(false)
    }
  }

  const { staticColumns, tableColumns } = useMemo(
    () =>
      buildOrganizationMemberColumns(t, {
        onEdit: startEdit,
        onRemove: setRemoveTarget,
      }),
    [startEdit, setRemoveTarget, t]
  )

  const { table } = useDataTable({
    data: members,
    columns: tableColumns,
    getRowId: (member) => String(member.user_id),
    enableSorting: false,
    columnFilters: EMPTY_COLUMN_FILTERS,
    globalFilter,
    onGlobalFilterChange: setGlobalFilter,
  })

  const removeName = removeTarget
    ? getTenantUserLabel(removeTarget.user, removeTarget.user_id)
    : ''
  const submitDisabled = isSubmitting || (!editingUserId && !selectedUser)
  let submitLabel = editingUserId ? t('Save changes') : t('Add member')
  if (isSubmitting) {
    submitLabel = t('Saving...')
  }

  return (
    <>
      {isPage ? (
        <DataTablePage
          table={table}
          columns={tableColumns}
          isLoading={isLoading}
          isFetching={isFetching}
          emptyTitle={t('No members found')}
          skeletonKeyPrefix='organization-members-skeleton'
          applyHeaderSize
          toolbarProps={{
            searchPlaceholder: t('Search members...'),
            searchDebounceMs: 500,
          }}
        />
      ) : (
        <div className='space-y-4'>
          <div className='flex items-center justify-end gap-2'>
            <Button size='sm' onClick={openCreate}>
              <Plus className='h-4 w-4' />
              {t('Add member')}
            </Button>
          </div>
          <StaticDataTable
            columns={staticColumns}
            data={members}
            getRowKey={(member) => member.user_id}
            empty={isLoading ? false : members.length === 0}
            emptyContent={isLoading ? t('Loading...') : t('No members found')}
          />
        </div>
      )}
      <Dialog
        open={formOpen}
        onOpenChange={handleFormOpenChange}
        title={editingUserId ? t('Edit member') : t('Add member')}
        footer={
          <>
            <Button
              variant='outline'
              onClick={() => handleFormOpenChange(false)}
            >
              {t('Cancel')}
            </Button>
            <Button
              onClick={() => {
                void handleSubmit()
              }}
              disabled={submitDisabled}
            >
              {submitLabel}
            </Button>
          </>
        }
      >
        <div className='grid gap-3 sm:grid-cols-2'>
          <div className='space-y-1'>
            <label
              htmlFor='organization-member-user-id'
              className='text-sm font-medium'
            >
              {t('User')}
            </label>
            <TenantUserPicker
              id='organization-member-user-id'
              organizationId={organizationId}
              excludeMembers
              excludeUserIds={members.map((member) => member.user_id)}
              value={selectedUser}
              onValueChange={setSelectedUser}
              disabled={!!editingUserId}
              aria-label={t('User')}
            />
          </div>
          <div className='space-y-1'>
            <label className='text-sm font-medium'>{t('Role')}</label>
            <Combobox
              options={roleOptions}
              value={role}
              onValueChange={(value) =>
                setRole(value ?? ORGANIZATION_ROLE.MEMBER)
              }
              aria-label={t('Role')}
            />
          </div>
          <div className='flex items-center justify-between gap-3 sm:col-span-2'>
            <div>
              <div className='text-sm font-medium'>{t('Unlimited budget')}</div>
              <div className='text-muted-foreground text-xs'>
                {t(
                  'When disabled, this member stops spending once the budget is reached.'
                )}
              </div>
            </div>
            <Switch
              aria-label={t('Unlimited budget')}
              checked={unlimitedBudget}
              onCheckedChange={setUnlimitedBudget}
            />
          </div>
          {!unlimitedBudget ? (
            <div className='space-y-1'>
              <label
                htmlFor='organization-member-budget'
                className='text-sm font-medium'
              >
                {t('Member budget ({{currency}})', {
                  currency: currencyLabel,
                })}
              </label>
              <Input
                id='organization-member-budget'
                type='number'
                min='0'
                step={quotaStep}
                value={budgetAmount}
                onChange={(event) =>
                  setBudgetAmount(Number.parseFloat(event.target.value) || 0)
                }
              />
            </div>
          ) : null}
        </div>
      </Dialog>
      <ConfirmDialog
        destructive
        open={!!removeTarget}
        onOpenChange={(open) => {
          if (!open) setRemoveTarget(null)
        }}
        title={t('Remove member')}
        desc={t(
          'Remove {{name}} from this organization? Their team and project memberships and personal API keys in this organization will also be deleted.',
          { name: removeName }
        )}
        confirmText={t('Remove')}
        isLoading={isRemoving}
        handleConfirm={() => {
          void handleRemove()
        }}
      />
    </>
  )
})
