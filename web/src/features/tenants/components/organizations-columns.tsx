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
import type { ColumnDef } from '@tanstack/react-table'
import { Coins, KeyRound, Pencil, Trash2, UserPlus, Users } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { DataTableRowActionMenu } from '@/components/data-table'
import { Button } from '@/components/ui/button'
import {
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuShortcut,
} from '@/components/ui/dropdown-menu'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'

import { ORGANIZATION_ROLE } from '../constants'
import { getTenantDisplayName } from '../lib/tenant-display'
import type { Organization } from '../types'
import {
  TenantBudgetCell,
  TenantQuotaCell,
  TenantRateLimitCell,
  TenantStatusCell,
} from './tenant-cells'

type OrganizationColumnActions = {
  isAdmin: boolean
  isRoot: boolean
  onEdit: (organization: Organization) => void
  onMembers: (organization: Organization) => void
  onInvitations: (organization: Organization) => void
  onTokens: (organization: Organization) => void
  onQuota: (organization: Organization) => void
  onDelete: (organization: Organization) => void
}

export function useOrganizationColumns(props: OrganizationColumnActions) {
  const { t } = useTranslation()
  const {
    isAdmin,
    isRoot,
    onEdit,
    onMembers,
    onInvitations,
    onTokens,
    onQuota,
    onDelete,
  } = props

  return useMemo<ColumnDef<Organization>[]>(
    () => [
      {
        accessorKey: 'name',
        header: t('Name'),
        meta: { mobileTitle: true },
        cell: ({ row }) => {
          const organization = row.original
          const displayName = getTenantDisplayName(organization)
          return (
            <div className='min-w-0'>
              <div className='truncate text-sm font-medium'>{displayName}</div>
              {displayName !== organization.name && (
                <div className='text-muted-foreground truncate font-mono text-xs'>
                  {organization.name}
                </div>
              )}
            </div>
          )
        },
        size: 220,
      },
      {
        accessorKey: 'status',
        header: t('Status'),
        meta: { mobileBadge: true },
        cell: ({ row }) => <TenantStatusCell status={row.original.status} />,
        enableSorting: false,
        size: 100,
      },
      {
        id: 'models',
        header: t('Models'),
        meta: { mobileHidden: true },
        cell: ({ row }) => {
          const count = row.original.models?.length ?? 0
          return (
            <span className='text-sm'>
              {count > 0 ? t('{{count}} models', { count }) : t('All models')}
            </span>
          )
        },
        enableSorting: false,
        size: 120,
      },
      {
        id: 'budget',
        header: t('Budget'),
        meta: { mobileHidden: true },
        cell: ({ row }) => (
          <TenantBudgetCell
            spend={row.original.spend}
            maxBudget={row.original.max_budget}
          />
        ),
        enableSorting: false,
        size: 170,
      },
      {
        id: 'quota',
        header: t('Quota'),
        meta: { mobileHidden: true },
        cell: ({ row }) => (
          <TenantQuotaCell
            quota={row.original.quota}
            quotaOut={row.original.quota_out}
          />
        ),
        enableSorting: false,
        size: 170,
      },
      {
        id: 'rpm',
        header: t('RPM'),
        meta: { mobileHidden: true },
        cell: ({ row }) => (
          <TenantRateLimitCell value={row.original.rpm_limit} />
        ),
        enableSorting: false,
        size: 100,
      },
      {
        id: 'tpm',
        header: t('TPM'),
        meta: { mobileHidden: true },
        cell: ({ row }) => (
          <TenantRateLimitCell value={row.original.tpm_limit} />
        ),
        enableSorting: false,
        size: 110,
      },
      {
        id: 'actions',
        header: () => t('Actions'),
        meta: { pinned: 'right' as const },
        cell: ({ row }) => {
          const organization = row.original
          const canManageMembers =
            isAdmin || organization.my_role === ORGANIZATION_ROLE.ADMIN
          if (!isRoot && !canManageMembers) {
            return <span className='text-muted-foreground text-sm'>-</span>
          }
          return (
            <div className='-ml-1.5 flex items-center gap-1'>
              {isRoot && (
                <Tooltip>
                  <TooltipTrigger
                    render={
                      <Button
                        variant='ghost'
                        size='icon-sm'
                        aria-label={t('Edit')}
                        onClick={() => onEdit(organization)}
                      />
                    }
                  >
                    <Pencil aria-hidden='true' />
                  </TooltipTrigger>
                  <TooltipContent>{t('Edit')}</TooltipContent>
                </Tooltip>
              )}
              {canManageMembers && (
                <DataTableRowActionMenu
                  ariaLabel={t('Open menu')}
                  contentClassName='w-48'
                >
                  <DropdownMenuItem onClick={() => onMembers(organization)}>
                    {t('Members')}
                    <DropdownMenuShortcut>
                      <Users size={16} />
                    </DropdownMenuShortcut>
                  </DropdownMenuItem>
                  <DropdownMenuItem onClick={() => onInvitations(organization)}>
                    {t('Invite links')}
                    <DropdownMenuShortcut>
                      <UserPlus size={16} />
                    </DropdownMenuShortcut>
                  </DropdownMenuItem>
                  <DropdownMenuItem onClick={() => onTokens(organization)}>
                    {t('API Keys')}
                    <DropdownMenuShortcut>
                      <KeyRound size={16} />
                    </DropdownMenuShortcut>
                  </DropdownMenuItem>
                  <DropdownMenuItem onClick={() => onQuota(organization)}>
                    {t('Quota')}
                    <DropdownMenuShortcut>
                      <Coins size={16} />
                    </DropdownMenuShortcut>
                  </DropdownMenuItem>
                  {isRoot && (
                    <>
                      <DropdownMenuSeparator />
                      <DropdownMenuItem
                        variant='destructive'
                        onClick={() => onDelete(organization)}
                      >
                        {t('Delete')}
                        <DropdownMenuShortcut>
                          <Trash2 size={16} />
                        </DropdownMenuShortcut>
                      </DropdownMenuItem>
                    </>
                  )}
                </DataTableRowActionMenu>
              )}
            </div>
          )
        },
        enableSorting: false,
      },
    ],
    [
      isAdmin,
      isRoot,
      onDelete,
      onEdit,
      onInvitations,
      onMembers,
      onQuota,
      onTokens,
      t,
    ]
  )
}
