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
import { Pencil, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  StaticDataTable,
  type StaticDataTableColumn,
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
import { ROLE } from '@/lib/roles'
import { createServerError } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import {
  addProjectMember,
  deleteProjectMember,
  getProjectMembers,
  updateProjectMember,
} from '../api'
import {
  getProjectRoleLabel,
  getProjectRoleOptions,
  PROJECT_ROLE,
  TENANT_ERROR_MESSAGES,
  TENANT_ROLE,
  TENANT_SUCCESS_MESSAGES,
} from '../constants'
import { getTenantDisplayName, getTenantUserLabel } from '../lib/tenant-display'
import type { Project, ProjectMemberResponse, TenantUserBrief } from '../types'
import { TenantUserPicker } from './tenant-user-picker'

type ProjectMembersDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  project: Project | null
  onChanged?: () => void
}

// ProjectMembersDialog 管理项目成员、角色与成员额度。
export function ProjectMembersDialog(props: ProjectMembersDialogProps) {
  const { t } = useTranslation()
  const authRole = useAuthStore((state) => state.auth.user?.role ?? 0)
  const projectId = props.project?.id ?? 0
  const ownerId = props.project?.owner_id ?? 0
  const projectRole = props.project?.my_role ?? ''
  const canManage =
    authRole >= ROLE.ADMIN ||
    projectRole === TENANT_ROLE.ORGANIZATION_ADMIN ||
    projectRole === TENANT_ROLE.PROJECT_OWNER ||
    projectRole === TENANT_ROLE.TEAM_OWNER ||
    projectRole === TENANT_ROLE.PROJECT_ADMIN ||
    projectRole === TENANT_ROLE.TEAM_ADMIN
  const [editingUserId, setEditingUserId] = useState<number | null>(null)
  const [selectedUser, setSelectedUser] = useState<TenantUserBrief | null>(null)
  const [role, setRole] = useState<string>(PROJECT_ROLE.MEMBER)
  const [unlimitedBudget, setUnlimitedBudget] = useState(true)
  const [budgetAmount, setBudgetAmount] = useState(0)
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [removeTarget, setRemoveTarget] =
    useState<ProjectMemberResponse | null>(null)
  const [isRemoving, setIsRemoving] = useState(false)

  const roleOptions = getProjectRoleOptions(t)
  const quotaStep = getEditableQuotaStep()
  const currencyLabel = getCurrencyLabel()
  const editingOwner = editingUserId !== null && editingUserId === ownerId

  const {
    data: membersData,
    isLoading,
    refetch,
  } = useQuery({
    queryKey: ['project-members', projectId],
    queryFn: async () => {
      const result = await getProjectMembers(projectId)
      if (!result.success) {
        throw createServerError(
          result,
          t(TENANT_ERROR_MESSAGES.PROJECT_MEMBERS_LOAD_FAILED)
        )
      }
      return Array.isArray(result.data) ? result.data : []
    },
    enabled: props.open && projectId > 0,
    staleTime: 0,
  })
  const members = membersData ?? []

  const resetForm = () => {
    setEditingUserId(null)
    setSelectedUser(null)
    setRole(PROJECT_ROLE.MEMBER)
    setUnlimitedBudget(true)
    setBudgetAmount(0)
  }

  const handleOpenChange = (nextOpen: boolean) => {
    if (!nextOpen) {
      resetForm()
      setRemoveTarget(null)
    }
    props.onOpenChange(nextOpen)
  }

  const startEdit = (member: ProjectMemberResponse) => {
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
      member.user_id === ownerId || member.role === PROJECT_ROLE.ADMIN
        ? PROJECT_ROLE.ADMIN
        : PROJECT_ROLE.MEMBER
    )
    setUnlimitedBudget(member.max_budget < 0)
    setBudgetAmount(
      member.max_budget < 0 ? 0 : quotaUnitsToDollars(member.max_budget)
    )
  }

  const handleSubmit = async () => {
    if (!projectId) return
    const maxBudget = unlimitedBudget
      ? -1
      : parseQuotaFromDollars(budgetAmount || 0)

    if (editingUserId) {
      setIsSubmitting(true)
      try {
        const result = await updateProjectMember(projectId, editingUserId, {
          role,
          max_budget: maxBudget,
        })
        if (result.success) {
          toast.success(t(TENANT_SUCCESS_MESSAGES.PROJECT_MEMBER_UPDATED))
          resetForm()
          await refetch()
          props.onChanged?.()
        } else {
          handleServerError(
            result,
            t(TENANT_ERROR_MESSAGES.PROJECT_MEMBER_UPDATE_FAILED)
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
      const result = await addProjectMember(projectId, {
        user_id: selectedUser.id,
        role,
        max_budget: maxBudget,
      })
      if (result.success) {
        toast.success(t(TENANT_SUCCESS_MESSAGES.PROJECT_MEMBER_ADDED))
        resetForm()
        await refetch()
        props.onChanged?.()
      } else {
        handleServerError(
          result,
          t(TENANT_ERROR_MESSAGES.PROJECT_MEMBER_ADD_FAILED)
        )
      }
    } catch (error) {
      handleServerError(error, t(TENANT_ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setIsSubmitting(false)
    }
  }

  const handleRemove = async () => {
    if (!projectId || !removeTarget) return
    setIsRemoving(true)
    try {
      const result = await deleteProjectMember(projectId, removeTarget.user_id)
      if (result.success) {
        toast.success(t(TENANT_SUCCESS_MESSAGES.PROJECT_MEMBER_REMOVED))
        setRemoveTarget(null)
        if (editingUserId === removeTarget.user_id) {
          resetForm()
        }
        await refetch()
        props.onChanged?.()
      } else {
        handleServerError(
          result,
          t(TENANT_ERROR_MESSAGES.PROJECT_MEMBER_REMOVE_FAILED)
        )
      }
    } catch (error) {
      handleServerError(error, t(TENANT_ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setIsRemoving(false)
    }
  }

  const columns: StaticDataTableColumn<ProjectMemberResponse>[] = [
    {
      id: 'user',
      header: t('User'),
      cell: (member) => (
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
      ),
    },
    {
      id: 'role',
      header: t('Role'),
      cell: (member) => (
        <span className='text-sm'>
          {member.user_id === ownerId
            ? t('Project owner')
            : getProjectRoleLabel(member.role, t)}
        </span>
      ),
    },
    {
      id: 'max_budget',
      header: t('Max budget'),
      cell: (member) =>
        member.max_budget < 0 ? (
          <span className='text-muted-foreground text-sm'>
            {t('Unlimited')}
          </span>
        ) : (
          <span className='text-sm tabular-nums'>
            {formatQuotaWithCurrency(member.max_budget, { abbreviate: false })}
          </span>
        ),
    },
    {
      id: 'spend',
      header: t('Spend'),
      cell: (member) => (
        <span className='text-sm tabular-nums'>
          {formatQuotaWithCurrency(member.spend, { abbreviate: false })}
        </span>
      ),
    },
  ]

  if (canManage) {
    columns.push({
      id: 'actions',
      header: '',
      className: 'w-24 text-right',
      cell: (member) => (
        <div className='flex justify-end gap-1'>
          <Button
            variant='ghost'
            size='icon-sm'
            aria-label={t('Edit')}
            onClick={() => startEdit(member)}
          >
            <Pencil />
          </Button>
          {member.user_id !== ownerId && (
            <Button
              variant='ghost'
              size='icon-sm'
              aria-label={t('Remove member')}
              onClick={() => setRemoveTarget(member)}
            >
              <Trash2 />
            </Button>
          )}
        </div>
      ),
    })
  }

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
      <Dialog
        open={props.open}
        onOpenChange={handleOpenChange}
        title={t('Project members')}
        description={
          props.project
            ? t('Manage members of {{name}}.', {
                name: getTenantDisplayName(props.project),
              })
            : undefined
        }
        contentClassName='sm:max-w-4xl'
        footer={
          <Button variant='outline' onClick={() => handleOpenChange(false)}>
            {t('Close')}
          </Button>
        }
      >
        <div className='space-y-4'>
          {canManage ? (
            <div className='bg-muted/30 space-y-3 rounded-lg border p-3'>
              <div className='flex items-center justify-between gap-2'>
                <h3 className='text-sm font-semibold'>
                  {editingUserId ? t('Edit member') : t('Add member')}
                </h3>
                {editingUserId ? (
                  <Button variant='ghost' size='sm' onClick={resetForm}>
                    {t('Cancel')}
                  </Button>
                ) : null}
              </div>
              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1'>
                  <label
                    htmlFor='project-member-user-id'
                    className='text-sm font-medium'
                  >
                    {t('User')}
                  </label>
                  <TenantUserPicker
                    id='project-member-user-id'
                    projectId={projectId}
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
                      setRole(value ?? PROJECT_ROLE.MEMBER)
                    }
                    aria-label={t('Role')}
                    disabled={editingOwner}
                  />
                  {editingOwner ? (
                    <p className='text-muted-foreground text-xs'>
                      {t(
                        'Owners are always administrators. Transfer ownership to change the owner.'
                      )}
                    </p>
                  ) : null}
                </div>
                <div className='flex items-center justify-between gap-3 sm:col-span-2'>
                  <div>
                    <div className='text-sm font-medium'>
                      {t('Unlimited budget')}
                    </div>
                    <div className='text-muted-foreground text-xs'>
                      {t(
                        'When disabled, this member stops spending once the budget is reached.'
                      )}
                    </div>
                  </div>
                  <Switch
                    checked={unlimitedBudget}
                    onCheckedChange={setUnlimitedBudget}
                  />
                </div>
                {!unlimitedBudget ? (
                  <div className='space-y-1'>
                    <label
                      htmlFor='project-member-budget'
                      className='text-sm font-medium'
                    >
                      {t('Member budget ({{currency}})', {
                        currency: currencyLabel,
                      })}
                    </label>
                    <Input
                      id='project-member-budget'
                      type='number'
                      min='0'
                      step={quotaStep}
                      value={budgetAmount}
                      onChange={(event) =>
                        setBudgetAmount(
                          Number.parseFloat(event.target.value) || 0
                        )
                      }
                    />
                  </div>
                ) : null}
              </div>
              <p className='text-muted-foreground text-xs'>
                {t('Project members must belong to the project team.')}
              </p>
              <div className='flex justify-end'>
                <Button
                  onClick={() => {
                    void handleSubmit()
                  }}
                  disabled={submitDisabled}
                >
                  {submitLabel}
                </Button>
              </div>
            </div>
          ) : null}
          <StaticDataTable
            columns={columns}
            data={members}
            getRowKey={(member) => member.user_id}
            empty={isLoading ? false : members.length === 0}
            emptyContent={isLoading ? t('Loading...') : t('No members found')}
          />
        </div>
      </Dialog>
      <ConfirmDialog
        destructive
        open={!!removeTarget}
        onOpenChange={(open) => {
          if (!open) setRemoveTarget(null)
        }}
        title={t('Remove member')}
        desc={t('Remove {{name}} from this project?', { name: removeName })}
        confirmText={t('Remove')}
        isLoading={isRemoving}
        handleConfirm={() => {
          void handleRemove()
        }}
      />
    </>
  )
}
