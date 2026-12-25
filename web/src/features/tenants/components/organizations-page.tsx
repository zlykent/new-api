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
import { getRouteApi } from '@tanstack/react-router'
import { Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { DataTablePage, useDataTable } from '@/components/data-table'
import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { useMediaQuery } from '@/hooks'
import { useTableUrlState } from '@/hooks/use-table-url-state'
import { handleServerError } from '@/lib/handle-server-error'
import { ROLE } from '@/lib/roles'
import { createServerError } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import { deleteOrganization, getOrganizations } from '../api'
import {
  ORGANIZATION_ROLE,
  TENANT_ERROR_MESSAGES,
  TENANT_SUCCESS_MESSAGES,
} from '../constants'
import { getTenantDisplayName } from '../lib/tenant-display'
import type { Organization } from '../types'
import { OrganizationInvitationsDialog } from './organization-invitations-dialog'
import { OrganizationMembersDialog } from './organization-members-dialog'
import { OrganizationMembersPage } from './organization-members-page'
import { OrganizationMutateDrawer } from './organization-mutate-drawer'
import { OrganizationTokensDialog } from './organization-tokens-dialog'
import { useOrganizationColumns } from './organizations-columns'
import { TenantQuotaDialog } from './tenant-quota-dialog'

const route = getRouteApi('/_authenticated/organizations/')

export function Organizations() {
  const user = useAuthStore((state) => state.auth.user)
  // root 管理组织本身；组织管理员进入「组织」时直接管理本组织成员，不展示组织列表。
  if (
    user &&
    user.role !== ROLE.SUPER_ADMIN &&
    user.organization?.role === ORGANIZATION_ROLE.ADMIN
  ) {
    return <OrganizationMembersPage organization={user.organization} />
  }
  return <OrganizationManagementPage />
}

function OrganizationManagementPage() {
  const { t } = useTranslation()
  const isMobile = useMediaQuery('(max-width: 640px)')
  const isAdmin = useAuthStore(
    (state) => (state.auth.user?.role ?? 0) >= ROLE.ADMIN
  )
  // 组织管理（创建、编辑、删除）仅 root 可用，其他管理员只负责成员管理。
  const isRoot = useAuthStore(
    (state) => state.auth.user?.role === ROLE.SUPER_ADMIN
  )
  const [refreshTrigger, setRefreshTrigger] = useState(0)
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [currentRow, setCurrentRow] = useState<Organization | undefined>(
    undefined
  )
  const [membersTarget, setMembersTarget] = useState<Organization | null>(null)
  const [invitationsTarget, setInvitationsTarget] =
    useState<Organization | null>(null)
  const [tokensTarget, setTokensTarget] = useState<Organization | null>(null)
  const [quotaTarget, setQuotaTarget] = useState<Organization | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Organization | null>(null)
  const [isDeleting, setIsDeleting] = useState(false)

  const {
    globalFilter,
    onGlobalFilterChange,
    columnFilters,
    onColumnFiltersChange,
    pagination,
    onPaginationChange,
    ensurePageInRange,
  } = useTableUrlState({
    search: route.useSearch(),
    navigate: route.useNavigate(),
    pagination: { defaultPage: 1, defaultPageSize: isMobile ? 10 : 20 },
    globalFilter: { enabled: true, key: 'filter' },
  })

  const { data, isLoading, isFetching } = useQuery({
    queryKey: [
      'organizations',
      pagination.pageIndex + 1,
      pagination.pageSize,
      globalFilter,
      refreshTrigger,
    ],
    queryFn: async () => {
      const result = await getOrganizations({
        p: pagination.pageIndex + 1,
        page_size: pagination.pageSize,
        keyword: globalFilter?.trim() || undefined,
      })
      if (!result.success) {
        throw createServerError(
          result,
          t(TENANT_ERROR_MESSAGES.ORGANIZATIONS_LOAD_FAILED)
        )
      }
      return {
        items: result.data?.items || [],
        total: result.data?.total || 0,
      }
    },
    placeholderData: (previousData) => previousData,
  })

  const organizations = data?.items || []
  const triggerRefresh = () => setRefreshTrigger((value) => value + 1)

  const columns = useOrganizationColumns({
    isAdmin,
    isRoot,
    onEdit: (organization) => {
      setCurrentRow(organization)
      setDrawerOpen(true)
    },
    onMembers: (organization) => setMembersTarget(organization),
    onInvitations: (organization) => setInvitationsTarget(organization),
    onTokens: (organization) => setTokensTarget(organization),
    onQuota: (organization) => setQuotaTarget(organization),
    onDelete: (organization) => setDeleteTarget(organization),
  })

  const { table } = useDataTable({
    data: organizations,
    columns,
    getRowId: (row) => String(row.id),
    columnFilters,
    globalFilter,
    pagination,
    onPaginationChange,
    onGlobalFilterChange,
    onColumnFiltersChange,
    manualPagination: true,
    manualFiltering: true,
    totalCount: data?.total || 0,
    ensurePageInRange,
  })

  const handleDelete = async () => {
    if (!deleteTarget) return
    setIsDeleting(true)
    try {
      const result = await deleteOrganization(deleteTarget.id)
      if (result.success) {
        toast.success(t(TENANT_SUCCESS_MESSAGES.ORGANIZATION_DELETED))
        setDeleteTarget(null)
        triggerRefresh()
      } else {
        handleServerError(
          result,
          t(TENANT_ERROR_MESSAGES.ORGANIZATION_DELETE_FAILED)
        )
      }
    } catch (error) {
      handleServerError(error, t(TENANT_ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setIsDeleting(false)
    }
  }

  const deleteName = deleteTarget ? getTenantDisplayName(deleteTarget) : ''

  return (
    <>
      <SectionPageLayout fixedContent>
        <SectionPageLayout.Title>{t('Organizations')}</SectionPageLayout.Title>
        {isRoot && (
          <SectionPageLayout.Actions>
            <Button
              size='sm'
              onClick={() => {
                setCurrentRow(undefined)
                setDrawerOpen(true)
              }}
            >
              <Plus className='h-4 w-4' />
              {t('Create Organization')}
            </Button>
          </SectionPageLayout.Actions>
        )}
        <SectionPageLayout.Content>
          <DataTablePage
            table={table}
            columns={columns}
            isLoading={isLoading}
            isFetching={isFetching}
            emptyTitle={t('No organizations found')}
            emptyDescription={t(
              'Organizations group teams and share budgets, rate limits, and custom parameters.'
            )}
            skeletonKeyPrefix='organizations-skeleton'
            applyHeaderSize
            toolbarProps={{
              searchPlaceholder: t('Search organizations...'),
              searchDebounceMs: 500,
            }}
          />
        </SectionPageLayout.Content>
      </SectionPageLayout>

      <OrganizationMutateDrawer
        open={drawerOpen}
        onOpenChange={(open) => {
          setDrawerOpen(open)
          if (!open) setCurrentRow(undefined)
        }}
        currentRow={currentRow}
        onSaved={triggerRefresh}
      />

      <OrganizationMembersDialog
        open={Boolean(membersTarget)}
        onOpenChange={(open) => {
          if (!open) setMembersTarget(null)
        }}
        organization={membersTarget}
        onChanged={triggerRefresh}
      />

      <OrganizationInvitationsDialog
        open={Boolean(invitationsTarget)}
        onOpenChange={(open) => {
          if (!open) setInvitationsTarget(null)
        }}
        organization={invitationsTarget}
      />

      <OrganizationTokensDialog
        open={Boolean(tokensTarget)}
        onOpenChange={(open) => {
          if (!open) setTokensTarget(null)
        }}
        organization={tokensTarget}
        onChanged={triggerRefresh}
      />

      <TenantQuotaDialog
        open={Boolean(quotaTarget)}
        onOpenChange={(open) => {
          if (!open) setQuotaTarget(null)
        }}
        targetType='organization'
        targetId={quotaTarget?.id ?? 0}
        targetName={quotaTarget ? getTenantDisplayName(quotaTarget) : ''}
        onChanged={triggerRefresh}
      />

      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onOpenChange={(open) => {
          if (!open && !isDeleting) setDeleteTarget(null)
        }}
        title={t('Delete organization')}
        desc={t('Delete organization {{name}}? Teams must be deleted first.', {
          name: deleteName,
        })}
        destructive
        isLoading={isDeleting}
        confirmText={t('Delete')}
        handleConfirm={handleDelete}
      />
    </>
  )
}
