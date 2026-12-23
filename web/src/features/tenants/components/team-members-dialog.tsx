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
  addTeamMember,
  deleteTeamMember,
  getTeamMembers,
  updateTeamMember,
} from '../api'
import {
  getTeamRoleLabel,
  getTeamRoleOptions,
  TEAM_ROLE,
  TENANT_ERROR_MESSAGES,
  TENANT_ROLE,
  TENANT_SUCCESS_MESSAGES,
} from '../constants'
import { getTenantDisplayName, getTenantUserLabel } from '../lib/tenant-display'
import type {
  TeamMemberResponse,
  TeamResponse,
  TenantUserBrief,
} from '../types'
import { TenantUserPicker } from './tenant-user-picker'

type TeamMembersDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  team: TeamResponse | null
  onChanged?: () => void
}

export function TeamMembersDialog(props: TeamMembersDialogProps) {
  const { t } = useTranslation()
  const authRole = useAuthStore((state) => state.auth.user?.role ?? 0)
  const teamId = props.team?.id ?? 0
  const ownerId = props.team?.owner_id ?? 0
  const teamRole = props.team?.my_role ?? ''
  const canManage =
    authRole >= ROLE.ADMIN ||
    teamRole === TENANT_ROLE.ORGANIZATION_ADMIN ||
    teamRole === TENANT_ROLE.TEAM_OWNER ||
    teamRole === TENANT_ROLE.TEAM_ADMIN
  const [editingUserId, setEditingUserId] = useState<number | null>(null)
  const [selectedUser, setSelectedUser] = useState<TenantUserBrief | null>(null)
  const [role, setRole] = useState<string>(TEAM_ROLE.USER)
  const [unlimitedBudget, setUnlimitedBudget] = useState(true)
  const [budgetAmount, setBudgetAmount] = useState(0)
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [removeTarget, setRemoveTarget] = useState<TeamMemberResponse | null>(
    null
  )
  const [isRemoving, setIsRemoving] = useState(false)

  const roleOptions = getTeamRoleOptions(t)
  const quotaStep = getEditableQuotaStep()
  const currencyLabel = getCurrencyLabel()
  const editingOwner = editingUserId !== null && editingUserId === ownerId

  const {
    data: membersData,
    isLoading,
    refetch,
  } = useQuery({
    queryKey: ['team-members', teamId],
    queryFn: async () => {
      const result = await getTeamMembers(teamId)
      if (!result.success) {
        throw createServerError(
          result,
          t(TENANT_ERROR_MESSAGES.TEAM_MEMBERS_LOAD_FAILED)
        )
      }
      return Array.isArray(result.data) ? result.data : []
    },
    enabled: props.open && teamId > 0,
    staleTime: 0,
  })
  const members = membersData ?? []

  const resetForm = () => {
    setEditingUserId(null)
    setSelectedUser(null)
    setRole(TEAM_ROLE.USER)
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

  const startEdit = (member: TeamMemberResponse) => {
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
      member.user_id === ownerId || member.role === TEAM_ROLE.ADMIN
        ? TEAM_ROLE.ADMIN
        : TEAM_ROLE.USER
    )
    setUnlimitedBudget(member.max_budget_in_team < 0)
    setBudgetAmount(
      member.max_budget_in_team < 0
        ? 0
        : quotaUnitsToDollars(member.max_budget_in_team)
    )
  }

  const handleSubmit = async () => {
    if (!teamId) return
    const maxBudgetInTeam = unlimitedBudget
      ? -1
      : parseQuotaFromDollars(budgetAmount || 0)

    if (editingUserId) {
      setIsSubmitting(true)
      try {
        const result = await updateTeamMember(teamId, editingUserId, {
          role,
          max_budget_in_team: maxBudgetInTeam,
        })
        if (result.success) {
          toast.success(t(TENANT_SUCCESS_MESSAGES.TEAM_MEMBER_UPDATED))
          resetForm()
          await refetch()
          props.onChanged?.()
        } else {
          handleServerError(
            result,
            t(TENANT_ERROR_MESSAGES.TEAM_MEMBER_UPDATE_FAILED)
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
      const result = await addTeamMember(teamId, {
        user_id: selectedUser.id,
        role,
        max_budget_in_team: maxBudgetInTeam,
      })
      if (result.success) {
        toast.success(t(TENANT_SUCCESS_MESSAGES.TEAM_MEMBER_ADDED))
        resetForm()
        await refetch()
        props.onChanged?.()
      } else {
        handleServerError(
          result,
          t(TENANT_ERROR_MESSAGES.TEAM_MEMBER_ADD_FAILED)
        )
      }
    } catch (error) {
      handleServerError(error, t(TENANT_ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setIsSubmitting(false)
    }
  }

  const handleRemove = async () => {
    if (!teamId || !removeTarget) return
    setIsRemoving(true)
    try {
      const result = await deleteTeamMember(teamId, removeTarget.user_id)
      if (result.success) {
        toast.success(t(TENANT_SUCCESS_MESSAGES.TEAM_MEMBER_REMOVED))
        setRemoveTarget(null)
        if (editingUserId === removeTarget.user_id) {
          resetForm()
        }
        await refetch()
        props.onChanged?.()
      } else {
        handleServerError(
          result,
          t(TENANT_ERROR_MESSAGES.TEAM_MEMBER_REMOVE_FAILED)
        )
      }
    } catch (error) {
      handleServerError(error, t(TENANT_ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setIsRemoving(false)
    }
  }

  const columns: StaticDataTableColumn<TeamMemberResponse>[] = [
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
            ? t('Team owner')
            : getTeamRoleLabel(member.role, t)}
        </span>
      ),
    },
    {
      id: 'max_budget',
      header: t('Max budget'),
      cell: (member) =>
        member.max_budget_in_team < 0 ? (
          <span className='text-muted-foreground text-sm'>
            {t('Unlimited')}
          </span>
        ) : (
          <span className='text-sm tabular-nums'>
            {formatQuotaWithCurrency(member.max_budget_in_team, {
              abbreviate: false,
            })}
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
        title={t('Team members')}
        description={
          props.team
            ? t('Manage members of {{name}}.', {
                name: getTenantDisplayName(props.team),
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
                    htmlFor='team-member-user-id'
                    className='text-sm font-medium'
                  >
                    {t('User')}
                  </label>
                  <TenantUserPicker
                    id='team-member-user-id'
                    teamId={teamId}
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
                    onValueChange={(value) => setRole(value ?? TEAM_ROLE.USER)}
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
                      htmlFor='team-member-budget'
                      className='text-sm font-medium'
                    >
                      {t('Member budget ({{currency}})', {
                        currency: currencyLabel,
                      })}
                    </label>
                    <Input
                      id='team-member-budget'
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
        desc={t(
          'Remove {{name}} from this team? Team API keys created for them will also be deleted.',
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
}
