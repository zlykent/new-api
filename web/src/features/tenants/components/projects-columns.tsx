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
import { ArrowRightLeft, Coins, Pencil, Trash2, Users } from 'lucide-react'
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
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { TENANT_ROLE } from '../constants'
import { getTenantDisplayName, getTenantUserLabel } from '../lib/tenant-display'
import type { Project } from '../types'
import {
  TenantBudgetCell,
  TenantQuotaCell,
  TenantRateLimitCell,
  TenantStatusCell,
} from './tenant-cells'

type ProjectColumnActions = {
  teamNames: Map<number, string>
  onEdit: (project: Project) => void
  onMembers: (project: Project) => void
  onQuota: (project: Project) => void
  onTransferOwner: (project: Project) => void
  onDelete: (project: Project) => void
}

export function useProjectColumns(props: ProjectColumnActions) {
  const { t } = useTranslation()
  const { teamNames, onEdit, onMembers, onQuota, onTransferOwner, onDelete } =
    props
  const isAdmin = useAuthStore(
    (state) => (state.auth.user?.role ?? 0) >= ROLE.ADMIN
  )

  return useMemo<ColumnDef<Project>[]>(
    () => [
      {
        accessorKey: 'name',
        header: t('Name'),
        meta: { mobileTitle: true },
        cell: ({ row }) => {
          const project = row.original
          const displayName = getTenantDisplayName(project)
          return (
            <div className='min-w-0'>
              <div className='truncate text-sm font-medium'>{displayName}</div>
              {displayName !== project.name && (
                <div className='text-muted-foreground truncate font-mono text-xs'>
                  {project.name}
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
        id: 'team',
        header: t('Team'),
        meta: { mobileHidden: true },
        cell: ({ row }) => {
          const project = row.original
          const teamName = teamNames.get(project.team_id)
          if (teamName) {
            return <span className='text-sm'>{teamName}</span>
          }
          return (
            <span className='text-sm'>
              {t('Team #{{id}}', { id: project.team_id })}
            </span>
          )
        },
        enableSorting: false,
        size: 180,
      },
      {
        id: 'owner',
        header: t('Owner'),
        meta: { mobileHidden: true },
        cell: ({ row }) => {
          const project = row.original
          const ownerId = project.owner_id ?? 0
          if (ownerId <= 0 && !project.owner) {
            return <span className='text-muted-foreground text-sm'>-</span>
          }
          return (
            <span className='text-sm'>
              {getTenantUserLabel(project.owner, ownerId)}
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
        id: 'model_limits',
        header: t('Model limits'),
        meta: { mobileHidden: true },
        cell: ({ row }) => {
          const rpmCount = Object.keys(
            row.original.model_rpm_limits || {}
          ).length
          const tpmCount = Object.keys(
            row.original.model_tpm_limits || {}
          ).length
          return (
            <span className='text-sm tabular-nums'>
              {t('RPM {{rpm}} / TPM {{tpm}}', { rpm: rpmCount, tpm: tpmCount })}
            </span>
          )
        },
        enableSorting: false,
        size: 150,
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
          const project = row.original
          const role = project.my_role ?? ''
          if (!role && !isAdmin) {
            return <span className='text-muted-foreground text-sm'>-</span>
          }
          const canManage =
            isAdmin ||
            role === TENANT_ROLE.ORGANIZATION_ADMIN ||
            role === TENANT_ROLE.PROJECT_OWNER ||
            role === TENANT_ROLE.TEAM_OWNER ||
            role === TENANT_ROLE.PROJECT_ADMIN ||
            role === TENANT_ROLE.TEAM_ADMIN
          const canTransfer =
            isAdmin ||
            role === TENANT_ROLE.ORGANIZATION_ADMIN ||
            role === TENANT_ROLE.PROJECT_OWNER ||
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
                        onClick={() => onEdit(project)}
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
                <DropdownMenuItem onClick={() => onMembers(project)}>
                  {t('Members')}
                  <DropdownMenuShortcut>
                    <Users size={16} />
                  </DropdownMenuShortcut>
                </DropdownMenuItem>
                {canManage ? (
                  <DropdownMenuItem onClick={() => onQuota(project)}>
                    {t('Quota')}
                    <DropdownMenuShortcut>
                      <Coins size={16} />
                    </DropdownMenuShortcut>
                  </DropdownMenuItem>
                ) : null}
                {canTransfer ? (
                  <DropdownMenuItem onClick={() => onTransferOwner(project)}>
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
                      onClick={() => onDelete(project)}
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
      onTransferOwner,
      isAdmin,
      t,
      teamNames,
    ]
  )
}
