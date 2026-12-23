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
import { useTranslation } from 'react-i18next'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'

import { getTenantDisplayName } from '../lib/tenant-display'
import type { Organization } from '../types'
import { OrganizationMembersManager } from './organization-members-manager'

type OrganizationMembersDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  organization: Organization | null
  onChanged?: () => void
}

// OrganizationMembersDialog 在弹窗中复用组织成员管理面板。
export function OrganizationMembersDialog(
  props: OrganizationMembersDialogProps
) {
  const { t } = useTranslation()

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Organization members')}
      description={
        props.organization
          ? t('Manage members of {{name}}.', {
              name: getTenantDisplayName(props.organization),
            })
          : undefined
      }
      contentClassName='sm:max-w-4xl'
      footer={
        <Button variant='outline' onClick={() => props.onOpenChange(false)}>
          {t('Close')}
        </Button>
      }
    >
      <OrganizationMembersManager
        organizationId={props.organization?.id ?? 0}
        onChanged={props.onChanged}
      />
    </Dialog>
  )
}
