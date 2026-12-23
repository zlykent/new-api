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

import { deleteProject, getProjects, getTeams } from '../api'
import { TENANT_ERROR_MESSAGES, TENANT_SUCCESS_MESSAGES } from '../constants'
import { fetchAllPages } from '../lib/fetch-all-pages'
import { getTenantDisplayName, getTenantUserLabel } from '../lib/tenant-display'
import type { Project } from '../types'
import { ProjectMembersDialog } from './project-members-dialog'
import { ProjectMutateDrawer } from './project-mutate-drawer'
import { useProjectColumns } from './projects-columns'
import { TenantQuotaDialog } from './tenant-quota-dialog'
import { TransferOwnerDialog } from './transfer-owner-dialog'

const route = getRouteApi('/_authenticated/projects/')

export function Projects() {
  const { t } = useTranslation()
  const isMobile = useMediaQuery('(max-width: 640px)')
  const search = route.useSearch()
  const navigate = route.useNavigate()
  const teamFilter =
    typeof search.teamId === 'number' && search.teamId > 0 ? search.teamId : 0
  const setTeamFilter = (teamId: number) => {
    void navigate({
      search: (prev) => ({
        ...prev,
        page: undefined,
        teamId: teamId > 0 ? teamId : undefined,
      }),
    })
  }

  const [refreshTrigger, setRefreshTrigger] = useState(0)
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [currentRow, setCurrentRow] = useState<Project | undefined>(undefined)
  const [membersTarget, setMembersTarget] = useState<Project | null>(null)
  const [quotaTarget, setQuotaTarget] = useState<Project | null>(null)
  const [transferTarget, setTransferTarget] = useState<Project | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Project | null>(null)
  const [isDeleting, setIsDeleting] = useState(false)

  const { data: teamsData } = useQuery({
    queryKey: ['tenant-teams-options'],
    queryFn: async () =>
      requireServerSuccess(
        await fetchAllPages((p) => getTeams({ page_size: 100, p }))
      ),
    staleTime: 0,
  })

  const teams = useMemo(() => {
    const items = teamsData?.data?.items
    return Array.isArray(items) ? items : []
  }, [teamsData])

  const teamNames = useMemo(() => {
    const names = new Map<number, string>()
    for (const team of teams) {
      names.set(team.id, getTenantDisplayName(team))
    }
    return names
  }, [teams])

  const teamOptions = useMemo(() => {
    const options = [
      { value: '0', label: t('All teams') },
      ...teams.map((team) => ({
        value: String(team.id),
        label: getTenantDisplayName(team),
      })),
    ]
    if (teamFilter > 0 && !teams.some((team) => team.id === teamFilter)) {
      options.push({
        value: String(teamFilter),
        label: t('Team #{{id}}', { id: teamFilter }),
      })
    }
    return options
  }, [t, teamFilter, teams])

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
      'projects',
      pagination.pageIndex + 1,
      pagination.pageSize,
      globalFilter,
      teamFilter,
      refreshTrigger,
    ],
    queryFn: async () => {
      const result = await getProjects({
        p: pagination.pageIndex + 1,
        page_size: pagination.pageSize,
        keyword: globalFilter?.trim() || undefined,
        team_id: teamFilter || undefined,
      })
      if (!result.success) {
        throw createServerError(
          result,
          t(TENANT_ERROR_MESSAGES.PROJECTS_LOAD_FAILED)
        )
      }
      return {
        items: result.data?.items || [],
        total: result.data?.total || 0,
      }
    },
    placeholderData: (previousData) => previousData,
  })

  const projects = data?.items || []
  const triggerRefresh = () => setRefreshTrigger((value) => value + 1)

  const columns = useProjectColumns({
    teamNames,
    onEdit: (project) => {
      setCurrentRow(project)
      setDrawerOpen(true)
    },
    onMembers: (project) => setMembersTarget(project),
    onQuota: (project) => setQuotaTarget(project),
    onTransferOwner: (project) => setTransferTarget(project),
    onDelete: (project) => setDeleteTarget(project),
  })

  const { table } = useDataTable({
    data: projects,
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
      const result = await deleteProject(deleteTarget.id)
      if (result.success) {
        toast.success(t(TENANT_SUCCESS_MESSAGES.PROJECT_DELETED))
        setDeleteTarget(null)
        triggerRefresh()
      } else {
        handleServerError(
          result,
          t(TENANT_ERROR_MESSAGES.PROJECT_DELETE_FAILED)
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
        <SectionPageLayout.Title>{t('Projects')}</SectionPageLayout.Title>
        <SectionPageLayout.Actions>
          <Button
            size='sm'
            onClick={() => {
              setCurrentRow(undefined)
              setDrawerOpen(true)
            }}
          >
            <Plus className='h-4 w-4' />
            {t('Create Project')}
          </Button>
        </SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          <DataTablePage
            table={table}
            columns={columns}
            isLoading={isLoading}
            isFetching={isFetching}
            emptyTitle={t('No projects found')}
            emptyDescription={t(
              'Projects scope budgets, per-model rate limits, and API keys within a team.'
            )}
            skeletonKeyPrefix='projects-skeleton'
            applyHeaderSize
            toolbarProps={{
              searchPlaceholder: t('Search projects...'),
              searchDebounceMs: 500,
              hasAdditionalFilters: teamFilter > 0,
              onReset: () => setTeamFilter(0),
              additionalSearch: (
                <Combobox
                  options={teamOptions}
                  value={String(teamFilter)}
                  onValueChange={(value) => setTeamFilter(Number(value) || 0)}
                  placeholder={t('All teams')}
                  searchPlaceholder={t('Search teams...')}
                  aria-label={t('Filter by team')}
                  className='w-full sm:w-56'
                />
              ),
            }}
          />
        </SectionPageLayout.Content>
      </SectionPageLayout>

      <ProjectMutateDrawer
        open={drawerOpen}
        onOpenChange={(open) => {
          setDrawerOpen(open)
          if (!open) setCurrentRow(undefined)
        }}
        currentRow={currentRow}
        defaultTeamId={teamFilter || undefined}
        onSaved={triggerRefresh}
      />

      <ProjectMembersDialog
        open={Boolean(membersTarget)}
        onOpenChange={(open) => {
          if (!open) setMembersTarget(null)
        }}
        project={membersTarget}
        onChanged={triggerRefresh}
      />

      <TenantQuotaDialog
        open={Boolean(quotaTarget)}
        onOpenChange={(open) => {
          if (!open) setQuotaTarget(null)
        }}
        targetType='project'
        targetId={quotaTarget?.id ?? 0}
        targetName={quotaTarget ? getTenantDisplayName(quotaTarget) : ''}
        parentName={
          quotaTarget ? teamNames.get(quotaTarget.team_id) : undefined
        }
        onChanged={triggerRefresh}
      />

      <TransferOwnerDialog
        open={Boolean(transferTarget)}
        onOpenChange={(open) => {
          if (!open) setTransferTarget(null)
        }}
        targetType='project'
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
        title={t('Delete project')}
        desc={t(
          'Delete project {{name}}? API keys using this project must be removed first.',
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
