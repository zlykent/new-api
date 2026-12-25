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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, Plus } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { CopyButton } from '@/components/copy-button'
import {
  StaticDataTable,
  type StaticDataTableColumn,
} from '@/components/data-table'
import { Dialog } from '@/components/dialog'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { InputGroup, InputGroupInput } from '@/components/ui/input-group'
import { Label } from '@/components/ui/label'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { formatTimestampToDate } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { createServerError } from '@/lib/server-error-message'
import { cn } from '@/lib/utils'

import {
  createOrganizationInvitation,
  getOrganizationInvitations,
  revokeOrganizationInvitation,
} from '../api'
import { TENANT_ERROR_MESSAGES, TENANT_SUCCESS_MESSAGES } from '../constants'
import {
  buildOrganizationInvitationPayload,
  getInvitationExpiryMaxValue,
  getOrganizationInvitationLink,
  getOrganizationInvitationStatus,
  MAX_ORGANIZATION_INVITATION_USES,
  type OrganizationInvitationExpiryMode,
  type OrganizationInvitationUsageMode,
} from '../lib/invitation'
import { getTenantDisplayName } from '../lib/tenant-display'
import type {
  OrganizationInvitation,
  OrganizationInvitationPayload,
} from '../types'

type OrganizationInvitationsDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  organization: {
    id: number
    name: string
    display_name?: string
  } | null
}

export function OrganizationInvitationsDialog(
  props: OrganizationInvitationsDialogProps
) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const organizationId = props.organization?.id ?? 0
  const [usageMode, setUsageMode] =
    useState<OrganizationInvitationUsageMode>('one_time')
  const [maxUsesInput, setMaxUsesInput] = useState('10')
  const [expiryMode, setExpiryMode] =
    useState<OrganizationInvitationExpiryMode>('days')
  const [expiryValueInput, setExpiryValueInput] = useState('7')
  const [revokeTarget, setRevokeTarget] =
    useState<OrganizationInvitation | null>(null)

  const invitationsQuery = useQuery({
    queryKey: ['organization-invitations', organizationId],
    queryFn: async () => {
      const result = await getOrganizationInvitations(organizationId)
      if (!result.success) {
        throw createServerError(
          result,
          t(TENANT_ERROR_MESSAGES.INVITATIONS_LOAD_FAILED)
        )
      }
      return Array.isArray(result.data) ? result.data : []
    },
    enabled: props.open && organizationId > 0,
  })
  const invitations = invitationsQuery.data ?? []

  const draftPayload = useMemo(
    () =>
      buildOrganizationInvitationPayload({
        usageMode,
        maxUses: Number(maxUsesInput),
        expiryMode,
        expiryValue: Number(expiryValueInput),
      }),
    [usageMode, maxUsesInput, expiryMode, expiryValueInput]
  )

  const createMutation = useMutation({
    mutationFn: async (payload: OrganizationInvitationPayload) => {
      const result = await createOrganizationInvitation(organizationId, payload)
      if (!result.success) {
        throw createServerError(
          result,
          t(TENANT_ERROR_MESSAGES.INVITATION_CREATE_FAILED)
        )
      }
      return result.data
    },
    onSuccess: async () => {
      toast.success(t(TENANT_SUCCESS_MESSAGES.INVITATION_CREATED))
      await queryClient.invalidateQueries({
        queryKey: ['organization-invitations', organizationId],
      })
    },
    onError: (error) => {
      handleServerError(
        error,
        t(TENANT_ERROR_MESSAGES.INVITATION_CREATE_FAILED)
      )
    },
  })

  const revokeMutation = useMutation({
    mutationFn: async (invitationId: number) => {
      const result = await revokeOrganizationInvitation(
        organizationId,
        invitationId
      )
      if (!result.success) {
        throw createServerError(
          result,
          t(TENANT_ERROR_MESSAGES.INVITATION_REVOKE_FAILED)
        )
      }
      return result.data
    },
    onSuccess: async () => {
      toast.success(t(TENANT_SUCCESS_MESSAGES.INVITATION_REVOKED))
      setRevokeTarget(null)
      await queryClient.invalidateQueries({
        queryKey: ['organization-invitations', organizationId],
      })
    },
    onError: (error) => {
      handleServerError(
        error,
        t(TENANT_ERROR_MESSAGES.INVITATION_REVOKE_FAILED)
      )
    },
  })

  const handleOpenChange = (nextOpen: boolean) => {
    if (!nextOpen) {
      setRevokeTarget(null)
    }
    props.onOpenChange(nextOpen)
  }

  const handleCreate = () => {
    if (!draftPayload || createMutation.isPending) return
    createMutation.mutate(draftPayload)
  }

  const columns: StaticDataTableColumn<OrganizationInvitation>[] = [
    {
      id: 'status',
      header: t('Status'),
      cell: (invitation) => {
        const status = getOrganizationInvitationStatus(invitation)
        if (status === 'revoked') {
          return (
            <StatusBadge
              label={t('Invalidated')}
              variant='danger'
              copyable={false}
              className='-ml-1.5'
            />
          )
        }
        if (status === 'expired') {
          return (
            <StatusBadge
              label={t('Expired')}
              variant='warning'
              copyable={false}
              className='-ml-1.5'
            />
          )
        }
        if (status === 'exhausted') {
          return (
            <StatusBadge
              label={t('Exhausted')}
              variant='warning'
              copyable={false}
              className='-ml-1.5'
            />
          )
        }
        return (
          <StatusBadge
            label={t('Active')}
            variant='success'
            copyable={false}
            className='-ml-1.5'
          />
        )
      },
    },
    {
      id: 'usage',
      header: t('Usage'),
      cell: (invitation) => (
        <span className='text-sm tabular-nums'>
          {invitation.max_uses > 0
            ? t('{{used}} / {{max}}', {
                used: invitation.used_count,
                max: invitation.max_uses,
              })
            : t('{{used}} / Unlimited', { used: invitation.used_count })}
        </span>
      ),
    },
    {
      id: 'expires',
      header: t('Expires'),
      cell: (invitation) => (
        <span className='text-sm'>
          {invitation.expires_at > 0
            ? formatTimestampToDate(invitation.expires_at)
            : t('Never expires')}
        </span>
      ),
    },
    {
      id: 'link',
      header: t('Invitation link'),
      cell: (invitation) => {
        const link = getOrganizationInvitationLink(invitation.token)
        const isActive =
          getOrganizationInvitationStatus(invitation) === 'active'
        return (
          <div className='flex items-center gap-1'>
            <span
              className={cn(
                'max-w-[240px] truncate font-mono text-xs',
                !isActive && 'text-muted-foreground line-through'
              )}
            >
              {link}
            </span>
            {isActive ? (
              <CopyButton
                value={link}
                tooltip={t('Copy invitation link')}
                aria-label={t('Copy invitation link')}
              />
            ) : null}
          </div>
        )
      },
    },
    {
      id: 'actions',
      header: '',
      className: 'w-24 text-right',
      cell: (invitation) => {
        if (getOrganizationInvitationStatus(invitation) !== 'active') {
          return <span className='text-muted-foreground text-sm'>-</span>
        }
        return (
          <Button
            variant='ghost'
            size='sm'
            className='text-destructive hover:text-destructive'
            onClick={() => setRevokeTarget(invitation)}
          >
            {t('Invalidate')}
          </Button>
        )
      },
    },
  ]

  let emptyContent = t('No invitation links yet')
  if (invitationsQuery.isLoading) {
    emptyContent = t('Loading...')
  } else if (invitationsQuery.isError) {
    emptyContent = t(TENANT_ERROR_MESSAGES.INVITATIONS_LOAD_FAILED)
  }

  return (
    <>
      <Dialog
        open={props.open}
        onOpenChange={handleOpenChange}
        title={t('Invite links')}
        description={
          props.organization
            ? t(
                'Create registration links for {{name}}. New users who sign up through a link join this organization automatically.',
                { name: getTenantDisplayName(props.organization) }
              )
            : undefined
        }
        contentClassName='sm:max-w-5xl'
        footer={
          <Button variant='outline' onClick={() => handleOpenChange(false)}>
            {t('Close')}
          </Button>
        }
      >
        <div className='space-y-4'>
          <form
            className='bg-muted/40 space-y-3 rounded-lg border p-3'
            onSubmit={(event) => {
              event.preventDefault()
              handleCreate()
            }}
          >
            <div className='text-sm font-medium'>
              {t('Create invitation link')}
            </div>
            <div className='grid gap-3 sm:grid-cols-2'>
              <div className='space-y-2'>
                <Label htmlFor='invitation-usage-mode'>{t('Usage mode')}</Label>
                <NativeSelect
                  id='invitation-usage-mode'
                  value={usageMode}
                  onChange={(event) =>
                    setUsageMode(
                      event.target.value as OrganizationInvitationUsageMode
                    )
                  }
                  className='w-full'
                >
                  <NativeSelectOption value='one_time'>
                    {t('One-time use')}
                  </NativeSelectOption>
                  <NativeSelectOption value='limited'>
                    {t('Limited number of users')}
                  </NativeSelectOption>
                  <NativeSelectOption value='unlimited'>
                    {t('Unlimited users')}
                  </NativeSelectOption>
                </NativeSelect>
              </div>
              {usageMode === 'limited' ? (
                <div className='space-y-2'>
                  <Label htmlFor='invitation-max-uses'>
                    {t('Maximum users')}
                  </Label>
                  <Input
                    id='invitation-max-uses'
                    type='number'
                    min={1}
                    max={MAX_ORGANIZATION_INVITATION_USES}
                    step={1}
                    value={maxUsesInput}
                    onChange={(event) => setMaxUsesInput(event.target.value)}
                  />
                </div>
              ) : null}
              <div className='space-y-2'>
                <Label htmlFor='invitation-expiry-mode'>
                  {t('Validity period')}
                </Label>
                <InputGroup className='focus-within:border-ring focus-within:ring-ring/50 focus-within:ring-3'>
                  {expiryMode !== 'permanent' ? (
                    <InputGroupInput
                      id='invitation-expiry-value'
                      type='number'
                      min={1}
                      max={getInvitationExpiryMaxValue(expiryMode)}
                      step={1}
                      value={expiryValueInput}
                      placeholder={t('Duration')}
                      aria-label={t('Duration')}
                      onChange={(event) =>
                        setExpiryValueInput(event.target.value)
                      }
                    />
                  ) : null}
                  <NativeSelect
                    id='invitation-expiry-mode'
                    value={expiryMode}
                    onChange={(event) =>
                      setExpiryMode(
                        event.target.value as OrganizationInvitationExpiryMode
                      )
                    }
                    className={cn(
                      'h-full shrink-0',
                      expiryMode === 'permanent'
                        ? 'w-full'
                        : 'border-input w-24 border-l [&_select]:h-full [&_select]:rounded-none [&_select]:border-0 [&_select]:bg-transparent [&_select]:pl-3 [&_select]:focus-visible:ring-0 dark:[&_select]:bg-transparent dark:[&_select]:hover:bg-transparent'
                    )}
                  >
                    <NativeSelectOption value='minutes'>
                      {t('Minutes')}
                    </NativeSelectOption>
                    <NativeSelectOption value='hours'>
                      {t('Hours')}
                    </NativeSelectOption>
                    <NativeSelectOption value='days'>
                      {t('Days')}
                    </NativeSelectOption>
                    <NativeSelectOption value='permanent'>
                      {t('Permanent')}
                    </NativeSelectOption>
                  </NativeSelect>
                </InputGroup>
              </div>
            </div>
            {!draftPayload ? (
              <p className='text-destructive text-xs'>
                {t('Enter a positive whole number within the allowed range.')}
              </p>
            ) : null}
            <div className='flex justify-end'>
              <Button
                type='submit'
                size='sm'
                disabled={!draftPayload || createMutation.isPending}
              >
                {createMutation.isPending ? (
                  <Loader2 className='h-4 w-4 animate-spin' />
                ) : (
                  <Plus className='h-4 w-4' />
                )}
                {t('Create link')}
              </Button>
            </div>
          </form>
          <div className='flex items-center justify-between'>
            <span className='text-muted-foreground text-sm'>
              {t('{{count}} invitation links', {
                count: invitations.length,
              })}
            </span>
          </div>
          <StaticDataTable
            columns={columns}
            data={invitations}
            getRowKey={(invitation) => invitation.id}
            empty={!invitationsQuery.isLoading && invitations.length === 0}
            emptyContent={emptyContent}
          />
        </div>
      </Dialog>
      <ConfirmDialog
        destructive
        open={Boolean(revokeTarget)}
        onOpenChange={(open) => {
          if (!open && !revokeMutation.isPending) {
            setRevokeTarget(null)
          }
        }}
        title={t('Invalidate invitation link')}
        desc={t(
          'Invalidate this invitation link? New users will no longer be able to join through it.'
        )}
        confirmText={t('Invalidate')}
        isLoading={revokeMutation.isPending}
        handleConfirm={() => {
          if (revokeTarget) {
            revokeMutation.mutate(revokeTarget.id)
          }
        }}
      />
    </>
  )
}
