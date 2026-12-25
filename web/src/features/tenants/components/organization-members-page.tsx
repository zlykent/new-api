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
import { Coins, KeyRound, Plus, UserPlus } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'

import { getTenantDisplayName } from '../lib/tenant-display'
import { OrganizationInvitationsDialog } from './organization-invitations-dialog'
import {
  OrganizationMembersManager,
  type OrganizationMembersManagerHandle,
} from './organization-members-manager'
import { OrganizationTokensDialog } from './organization-tokens-dialog'
import { TenantQuotaDialog } from './tenant-quota-dialog'

type OrganizationMembersPageProps = {
  organization: {
    id: number
    name: string
    display_name?: string
  }
}

// OrganizationMembersPage 供组织管理员直接管理本组织成员，不展示组织管理列表。
export function OrganizationMembersPage(props: OrganizationMembersPageProps) {
  const { t } = useTranslation()
  const managerRef = useRef<OrganizationMembersManagerHandle>(null)
  const [tokensOpen, setTokensOpen] = useState(false)
  const [invitationsOpen, setInvitationsOpen] = useState(false)
  const [quotaOpen, setQuotaOpen] = useState(false)
  const displayName = getTenantDisplayName(props.organization)

  return (
    <>
      <SectionPageLayout fixedContent>
        <SectionPageLayout.Title>
          <span className='flex min-w-0 items-center gap-2'>
            <span className='truncate'>{t('Organization members')}</span>
            <span className='text-muted-foreground truncate text-xs font-normal sm:text-sm'>
              {t('Manage members of {{name}}.', { name: displayName })}
            </span>
          </span>
        </SectionPageLayout.Title>
        <SectionPageLayout.Actions>
          <Button
            size='sm'
            variant='outline'
            onClick={() => setTokensOpen(true)}
          >
            <KeyRound className='h-4 w-4' />
            {t('API Keys')}
          </Button>
          <Button
            size='sm'
            variant='outline'
            onClick={() => setQuotaOpen(true)}
          >
            <Coins className='h-4 w-4' />
            {t('Quota')}
          </Button>
          <Button
            size='sm'
            variant='outline'
            onClick={() => setInvitationsOpen(true)}
          >
            <UserPlus className='h-4 w-4' />
            {t('Invite members')}
          </Button>
          <Button size='sm' onClick={() => managerRef.current?.openCreate()}>
            <Plus className='h-4 w-4' />
            {t('Add member')}
          </Button>
        </SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          <OrganizationMembersManager
            ref={managerRef}
            organizationId={props.organization.id}
            variant='page'
          />
        </SectionPageLayout.Content>
      </SectionPageLayout>
      <OrganizationTokensDialog
        open={tokensOpen}
        onOpenChange={setTokensOpen}
        organization={props.organization}
      />
      <OrganizationInvitationsDialog
        open={invitationsOpen}
        onOpenChange={setInvitationsOpen}
        organization={props.organization}
      />
      <TenantQuotaDialog
        open={quotaOpen}
        onOpenChange={setQuotaOpen}
        targetType='organization'
        targetId={props.organization.id}
        targetName={displayName}
      />
    </>
  )
}
