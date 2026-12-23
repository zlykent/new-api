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
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { DataTablePage, useDataTable } from '@/components/data-table'
import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { useMediaQuery } from '@/hooks'
import { useTableUrlState } from '@/hooks/use-table-url-state'
import { handleServerError } from '@/lib/handle-server-error'
import {
  createServerError,
  requireServerSuccess,
} from '@/lib/server-error-message'

import { deleteTeam, getOrganizations, getTeams } from '../api'
import { TENANT_ERROR_MESSAGES, TENANT_SUCCESS_MESSAGES } from '../constants'
import { fetchAllPages } from '../lib/fetch-all-pages'
import { getTenantDisplayName, getTenantUserLabel } from '../lib/tenant-display'
import type { TeamResponse } from '../types'
import { TeamMembersDialog } from './team-members-dialog'
import { TeamMutateDrawer } from './team-mutate-drawer'
import { TeamTokensDialog } from './team-tokens-dialog'
import { useTeamColumns } from './teams-columns'
import { TenantQuotaDialog } from './tenant-quota-dialog'
import { TransferOwnerDialog } from './transfer-owner-dialog'

const route = getRouteApi('/_authenticated/teams/')

export function Teams() {
  const { t } = useTranslation()
  const isMobile = useMediaQuery('(max-width: 640px)')
  const search = route.useSearch()
  const navigate = route.useNavigate()
  const organizationFilter =
    typeof search.organizationId === 'number' && search.organizationId > 0
      ? search.organizationId
      : 0
  const setOrganizationFilter = (organizationId: number) => {
    void navigate({
      search: (prev) => ({
        ...prev,
        page: undefined,
        organizationId: organizationId > 0 ? organizationId : undefined,
      }),
    })
  }

  const [refreshTrigger, setRefreshTrigger] = useState(0)
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [currentRow, setCurrentRow] = useState<TeamResponse | undefined>(
    undefined
  )
  const [membersTarget, setMembersTarget] = useState<TeamResponse | null>(null)
  const [tokensTarget, setTokensTarget] = useState<TeamResponse | null>(null)
  const [quotaTarget, setQuotaTarget] = useState<TeamResponse | null>(null)
  const [transferTarget, setTransferTarget] = useState<TeamResponse | null>(
    null
  )
  const [deleteTarget, setDeleteTarget] = useState<TeamResponse | null>(null)
  const [isDeleting, setIsDeleting] = useState(false)

  const { data: organizationsData } = useQuery({
    queryKey: ['tenant-organizations-options'],
    queryFn: async () =>
      requireServerSuccess(
        await fetchAllPages((p) => getOrganizations({ page_size: 100, p }))
      ),
    staleTime: 0,
  })

  const organizations = useMemo(() => {
    const items = organizationsData?.data?.items
    return Array.isArray(items) ? items : []
  }, [organizationsData])

  const organizationOptions = useMemo(() => {
    const options = [
      { value: '0', label: t('All organizations') },
      ...organizations.map((organization) => ({
        value: String(organization.id),
        label: getTenantDisplayName(organization),
      })),
    ]
    if (
      organizationFilter > 0 &&
      !organizations.some(
        (organization) => organization.id === organizationFilter
      )
    ) {
      options.push({
        value: String(organizationFilter),
        label: t('Organization #{{id}}', { id: organizationFilter }),
      })
    }
    return options
  }, [organizationFilter, organizations, t])

  const {
    globalFilter,
    onGlobalFilterChange,
    columnFilters,
    onColumnFiltersChange,
    pagination,
    onPaginationChange,
    ensurePageInRange,
  } = useTableUrlState({
    search,
    navigate,
    pagination: { defaultPage: 1, defaultPageSize: isMobile ? 10 : 20 },
    globalFilter: { enabled: true, key: 'filter' },
  })

  const { data, isLoading, isFetching } = useQuery({
    queryKey: [
      'teams',
      pagination.pageIndex + 1,
      pagination.pageSize,
      globalFilter,
      organizationFilter,
      refreshTrigger,
    ],
    queryFn: async () => {
      const result = await getTeams({
        p: pagination.pageIndex + 1,
        page_size: pagination.pageSize,
        keyword: globalFilter?.trim() || undefined,
        organization_id: organizationFilter || undefined,
      })
      if (!result.success) {
        throw createServerError(
          result,
          t(TENANT_ERROR_MESSAGES.TEAMS_LOAD_FAILED)
        )
      }
      return {
        items: result.data?.items || [],
        total: result.data?.total || 0,
      }
    },
    placeholderData: (previousData) => previousData,
  })

  const teams = data?.items || []
  const triggerRefresh = () => setRefreshTrigger((value) => value + 1)

  const columns = useTeamColumns({
    onEdit: (team) => {
      setCurrentRow(team)
      setDrawerOpen(true)
    },
    onMembers: (team) => setMembersTarget(team),
    onTokens: (team) => setTokensTarget(team),
    onQuota: (team) => setQuotaTarget(team),
    onTransferOwner: (team) => setTransferTarget(team),
    onDelete: (team) => setDeleteTarget(team),
  })

  const { table } = useDataTable({
    data: teams,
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
      const result = await deleteTeam(deleteTarget.id)
      if (result.success) {
        toast.success(t(TENANT_SUCCESS_MESSAGES.TEAM_DELETED))
        setDeleteTarget(null)
        triggerRefresh()
      } else {
        handleServerError(result, t(TENANT_ERROR_MESSAGES.TEAM_DELETE_FAILED))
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
        <SectionPageLayout.Title>{t('Teams')}</SectionPageLayout.Title>
        <SectionPageLayout.Actions>
          <Button
            size='sm'
            onClick={() => {
              setCurrentRow(undefined)
              setDrawerOpen(true)
            }}
          >
            <Plus className='h-4 w-4' />
            {t('Create Team')}
          </Button>
        </SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          <DataTablePage
            table={table}
            columns={columns}
            isLoading={isLoading}
            isFetching={isFetching}
            emptyTitle={t('No teams found')}
            emptyDescription={t(
              'Teams group projects, members, and API keys under shared policies.'
            )}
            skeletonKeyPrefix='teams-skeleton'
            applyHeaderSize
            toolbarProps={{
              searchPlaceholder: t('Search teams...'),
              searchDebounceMs: 500,
              hasAdditionalFilters: organizationFilter > 0,
              onReset: () => setOrganizationFilter(0),
              additionalSearch: (
                <Combobox
                  options={organizationOptions}
                  value={String(organizationFilter)}
                  onValueChange={(value) =>
                    setOrganizationFilter(Number(value) || 0)
                  }
                  placeholder={t('All organizations')}
                  searchPlaceholder={t('Search organizations...')}
                  aria-label={t('Filter by organization')}
                  className='w-full sm:w-56'
                />
              ),
            }}
          />
        </SectionPageLayout.Content>
      </SectionPageLayout>

      <TeamMutateDrawer
        open={drawerOpen}
        onOpenChange={(open) => {
          setDrawerOpen(open)
          if (!open) setCurrentRow(undefined)
        }}
        currentRow={currentRow}
        defaultOrganizationId={organizationFilter || undefined}
        onSaved={triggerRefresh}
      />

      <TeamMembersDialog
        open={Boolean(membersTarget)}
        onOpenChange={(open) => {
          if (!open) setMembersTarget(null)
        }}
        team={membersTarget}
        onChanged={triggerRefresh}
      />

      <TeamTokensDialog
        open={Boolean(tokensTarget)}
        onOpenChange={(open) => {
          if (!open) setTokensTarget(null)
        }}
        team={tokensTarget}
        onChanged={triggerRefresh}
      />

      <TenantQuotaDialog
        open={Boolean(quotaTarget)}
        onOpenChange={(open) => {
          if (!open) setQuotaTarget(null)
        }}
        targetType='team'
        targetId={quotaTarget?.id ?? 0}
        targetName={quotaTarget ? getTenantDisplayName(quotaTarget) : ''}
        parentName={quotaTarget?.organization_name || undefined}
        onChanged={triggerRefresh}
      />

      <TransferOwnerDialog
        open={Boolean(transferTarget)}
        onOpenChange={(open) => {
          if (!open) setTransferTarget(null)
        }}
        targetType='team'
        targetId={transferTarget?.id ?? 0}
        targetName={transferTarget ? getTenantDisplayName(transferTarget) : ''}
        currentOwnerId={transferTarget?.owner_id}
        currentOwnerName={
          transferTarget
            ? getTenantUserLabel(
                transferTarget.owner,
                transferTarget.owner_id
              ) || undefined
            : undefined
        }
        onTransferred={triggerRefresh}
      />

      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onOpenChange={(open) => {
          if (!open && !isDeleting) setDeleteTarget(null)
        }}
        title={t('Delete team')}
        desc={t(
          'Delete team {{name}}? Projects and API keys must be removed first.',
          { name: deleteName }
        )}
        destructive
        isLoading={isDeleting}
        confirmText={t('Delete')}
        handleConfirm={handleDelete}
      />
    </>
  )
}
