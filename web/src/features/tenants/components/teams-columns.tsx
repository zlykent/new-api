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
import {
  ArrowRightLeft,
  Coins,
  KeyRound,
  Pencil,
  Trash2,
  Users,
} from 'lucide-react'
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
import { formatQuotaWithCurrency } from '@/lib/currency'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { TENANT_ROLE } from '../constants'
import { getTenantDisplayName, getTenantUserLabel } from '../lib/tenant-display'
import type { TeamResponse } from '../types'
import {
  TenantBudgetCell,
  TenantQuotaCell,
  TenantRateLimitCell,
  TenantStatusCell,
} from './tenant-cells'

type TeamColumnActions = {
  onEdit: (team: TeamResponse) => void
  onMembers: (team: TeamResponse) => void
  onTokens: (team: TeamResponse) => void
  onQuota: (team: TeamResponse) => void
  onTransferOwner: (team: TeamResponse) => void
  onDelete: (team: TeamResponse) => void
}

export function useTeamColumns(props: TeamColumnActions) {
  const { t } = useTranslation()
  const { onEdit, onMembers, onTokens, onQuota, onTransferOwner, onDelete } =
    props
  const isAdmin = useAuthStore(
    (state) => (state.auth.user?.role ?? 0) >= ROLE.ADMIN
  )

  return useMemo<ColumnDef<TeamResponse>[]>(
    () => [
      {
        accessorKey: 'name',
        header: t('Name'),
        meta: { mobileTitle: true },
        cell: ({ row }) => {
          const team = row.original
          const displayName = getTenantDisplayName(team)
          return (
            <div className='min-w-0'>
              <div className='truncate text-sm font-medium'>{displayName}</div>
              {displayName !== team.name && (
                <div className='text-muted-foreground truncate font-mono text-xs'>
                  {team.name}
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
        id: 'organization',
        header: t('Organization'),
        meta: { mobileHidden: true },
        cell: ({ row }) => {
          const team = row.original
          if (team.organization_name) {
            return <span className='text-sm'>{team.organization_name}</span>
          }
          if (team.organization_id > 0) {
            return (
              <span className='text-sm'>
                {t('Organization #{{id}}', { id: team.organization_id })}
              </span>
            )
          }
          return <span className='text-muted-foreground text-sm'>-</span>
        },
        enableSorting: false,
        size: 180,
      },
      {
        id: 'owner',
        header: t('Owner'),
        meta: { mobileHidden: true },
        cell: ({ row }) => {
          const team = row.original
          const ownerId = team.owner_id ?? 0
          if (ownerId <= 0 && !team.owner) {
            return <span className='text-muted-foreground text-sm'>-</span>
          }
          return (
            <span className='text-sm'>
              {getTenantUserLabel(team.owner, ownerId)}
            </span>
          )
        },
        enableSorting: false,
        size: 140,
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
        id: 'member_budget',
        header: t('Member budget'),
        meta: { mobileHidden: true },
        cell: ({ row }) => {
          const budget = row.original.team_member_budget
          return (
            <span className='text-sm tabular-nums'>
              {budget < 0
                ? t('Unlimited')
                : formatQuotaWithCurrency(budget, { abbreviate: false })}
            </span>
          )
        },
        enableSorting: false,
        size: 150,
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
          const team = row.original
          const role = team.my_role ?? ''
          if (!role && !isAdmin) {
            return <span className='text-muted-foreground text-sm'>-</span>
          }
          const canManage =
            isAdmin ||
            role === TENANT_ROLE.ORGANIZATION_ADMIN ||
            role === TENANT_ROLE.TEAM_OWNER ||
            role === TENANT_ROLE.TEAM_ADMIN
          const canTransfer =
            isAdmin ||
            role === TENANT_ROLE.ORGANIZATION_ADMIN ||
            role === TENANT_ROLE.TEAM_OWNER
          return (
            <div className='-ml-1.5 flex items-center gap-1'>
              {canManage ? (
                <Tooltip>
                  <TooltipTrigger
                    render={
                      <Button
                        variant='ghost'
                        size='icon-sm'
                        aria-label={t('Edit')}
                        onClick={() => onEdit(team)}
                      />
                    }
                  >
                    <Pencil aria-hidden='true' />
                  </TooltipTrigger>
                  <TooltipContent>{t('Edit')}</TooltipContent>
                </Tooltip>
              ) : null}
              <DataTableRowActionMenu
                ariaLabel={t('Open menu')}
                contentClassName='w-48'
              >
                <DropdownMenuItem onClick={() => onMembers(team)}>
                  {t('Members')}
                  <DropdownMenuShortcut>
                    <Users size={16} />
                  </DropdownMenuShortcut>
                </DropdownMenuItem>
                {canManage ? (
                  <DropdownMenuItem onClick={() => onTokens(team)}>
                    {t('API Keys')}
                    <DropdownMenuShortcut>
                      <KeyRound size={16} />
                    </DropdownMenuShortcut>
                  </DropdownMenuItem>
                ) : null}
                {canManage ? (
                  <DropdownMenuItem onClick={() => onQuota(team)}>
                    {t('Quota')}
                    <DropdownMenuShortcut>
                      <Coins size={16} />
                    </DropdownMenuShortcut>
                  </DropdownMenuItem>
                ) : null}
                {canTransfer ? (
                  <DropdownMenuItem onClick={() => onTransferOwner(team)}>
                    {t('Transfer owner')}
                    <DropdownMenuShortcut>
                      <ArrowRightLeft size={16} />
                    </DropdownMenuShortcut>
                  </DropdownMenuItem>
                ) : null}
                {canManage ? (
                  <>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      variant='destructive'
                      onClick={() => onDelete(team)}
                    >
                      {t('Delete')}
                      <DropdownMenuShortcut>
                        <Trash2 size={16} />
                      </DropdownMenuShortcut>
                    </DropdownMenuItem>
                  </>
                ) : null}
              </DataTableRowActionMenu>
            </div>
          )
        },
        enableSorting: false,
      },
    ],
    [
      onDelete,
      onEdit,
      onMembers,
      onQuota,
      onTokens,
      onTransferOwner,
      isAdmin,
      t,
    ]
  )
}
