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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { handleServerError } from '@/lib/handle-server-error'

import { transferProjectOwner, transferTeamOwner } from '../api'
import { TENANT_ERROR_MESSAGES, TENANT_SUCCESS_MESSAGES } from '../constants'
import type { TenantUserBrief } from '../types'
import { TenantUserPicker } from './tenant-user-picker'

type TransferOwnerDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  targetType: 'team' | 'project'
  targetId: number
  targetName: string
  currentOwnerId?: number
  currentOwnerName?: string
  onTransferred?: () => void
}

// TransferOwnerDialog 将团队或项目的拥有者转移给指定用户。
export function TransferOwnerDialog(props: TransferOwnerDialogProps) {
  const { t } = useTranslation()
  const [selectedUser, setSelectedUser] = useState<TenantUserBrief | null>(null)
  const [isSubmitting, setIsSubmitting] = useState(false)

  const isTeam = props.targetType === 'team'

  const handleOpenChange = (nextOpen: boolean) => {
    if (!nextOpen) setSelectedUser(null)
    props.onOpenChange(nextOpen)
  }

  const handleSubmit = async () => {
    if (!props.targetId || !selectedUser) return
    setIsSubmitting(true)
    try {
      const result = isTeam
        ? await transferTeamOwner(props.targetId, selectedUser.id)
        : await transferProjectOwner(props.targetId, selectedUser.id)
      if (result.success) {
        toast.success(
          t(
            isTeam
              ? TENANT_SUCCESS_MESSAGES.TEAM_OWNER_TRANSFERRED
              : TENANT_SUCCESS_MESSAGES.PROJECT_OWNER_TRANSFERRED
          )
        )
        setSelectedUser(null)
        props.onTransferred?.()
        props.onOpenChange(false)
      } else {
        handleServerError(
          result,
          t(
            isTeam
              ? TENANT_ERROR_MESSAGES.TEAM_OWNER_TRANSFER_FAILED
              : TENANT_ERROR_MESSAGES.PROJECT_OWNER_TRANSFER_FAILED
          )
        )
      }
    } catch (error) {
      handleServerError(error, t(TENANT_ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setIsSubmitting(false)
    }
  }

  const title = isTeam ? t('Transfer team owner') : t('Transfer project owner')
  const submitDisabled =
    isSubmitting ||
    !selectedUser ||
    (props.currentOwnerId !== undefined &&
      props.currentOwnerId > 0 &&
      selectedUser.id === props.currentOwnerId)
  const submitLabel = isSubmitting ? t('Transferring...') : t('Transfer')

  return (
    <Dialog
      open={props.open}
      onOpenChange={handleOpenChange}
      title={title}
      description={t(
        'Transfer ownership of {{name}} to another user. The new owner becomes an administrator.',
        { name: props.targetName }
      )}
      contentClassName='sm:max-w-md'
      footer={
        <>
          <Button
            variant='outline'
            onClick={() => handleOpenChange(false)}
            disabled={isSubmitting}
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
      <div className='space-y-3'>
        {props.currentOwnerName ? (
          <p className='text-muted-foreground text-sm'>
            {t('Current owner: {{name}}', { name: props.currentOwnerName })}
          </p>
        ) : null}
        <div className='space-y-1'>
          <label
            htmlFor='transfer-owner-user-id'
            className='text-sm font-medium'
          >
            {t('New owner')}
          </label>
          <TenantUserPicker
            id='transfer-owner-user-id'
            projectId={isTeam ? undefined : props.targetId}
            teamId={isTeam ? props.targetId : undefined}
            value={selectedUser}
            onValueChange={setSelectedUser}
            disabled={isSubmitting}
            aria-label={t('New owner')}
          />
        </div>
        {isTeam ? null : (
          <p className='text-muted-foreground text-xs'>
            {t('The new owner must be a member of the project team.')}
          </p>
        )}
      </div>
    </Dialog>
  )
}
