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
import { Copy, Power, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  StaticDataTable,
  type StaticDataTableColumn,
} from '@/components/data-table'
import { Dialog } from '@/components/dialog'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import {
  deleteApiKey,
  fetchTokenKey,
  updateApiKeyStatus,
} from '@/features/keys/api'
import {
  API_KEY_STATUS,
  API_KEY_STATUSES,
  ERROR_MESSAGES as KEY_ERROR_MESSAGES,
  SUCCESS_MESSAGES as KEY_SUCCESS_MESSAGES,
} from '@/features/keys/constants'
import { copyToClipboard } from '@/lib/copy-to-clipboard'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { handleServerError } from '@/lib/handle-server-error'
import { createServerError } from '@/lib/server-error-message'

import { getProjects, getTeamTokens } from '../api'
import { TENANT_ERROR_MESSAGES, TENANT_SUCCESS_MESSAGES } from '../constants'
import { fetchAllPages } from '../lib/fetch-all-pages'
import { getTenantDisplayName } from '../lib/tenant-display'
import type { Project, TeamResponse, TeamToken } from '../types'

const PAGE_SIZE = 10

type TeamTokensDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  team: TeamResponse | null
  onChanged?: () => void
}

export function TeamTokensDialog(props: TeamTokensDialogProps) {
  const { t } = useTranslation()
  const teamId = props.team?.id ?? 0
  const [page, setPage] = useState(1)
  const [projectFilter, setProjectFilter] = useState(0)
  const [deleteTarget, setDeleteTarget] = useState<TeamToken | null>(null)
  const [isDeleting, setIsDeleting] = useState(false)
  const [copyingId, setCopyingId] = useState<number | null>(null)
  const [updatingId, setUpdatingId] = useState<number | null>(null)

  const { data: projectsData } = useQuery({
    queryKey: ['team-projects-options', teamId],
    queryFn: async () => {
      const result = await fetchAllPages<Project>((p) =>
        getProjects({ team_id: teamId, page_size: 100, p })
      )
      if (!result.success) {
        throw createServerError(
          result,
          t(TENANT_ERROR_MESSAGES.PROJECTS_LOAD_FAILED)
        )
      }
      const items: Project[] = Array.isArray(result.data?.items)
        ? result.data.items
        : []
      return items
    },
    enabled: props.open && teamId > 0,
    staleTime: 0,
  })
  const projects = useMemo(() => projectsData ?? [], [projectsData])

  const {
    data: tokensData,
    isLoading,
    refetch,
  } = useQuery({
    queryKey: ['team-tokens', teamId, page, projectFilter],
    queryFn: async () => {
      const result = await getTeamTokens(teamId, {
        p: page,
        page_size: PAGE_SIZE,
        project_id: projectFilter || undefined,
      })
      if (!result.success) {
        throw createServerError(
          result,
          t(TENANT_ERROR_MESSAGES.TEAM_TOKENS_LOAD_FAILED)
        )
      }
      return {
        items: Array.isArray(result.data?.items) ? result.data.items : [],
        total: result.data?.total ?? 0,
      }
    },
    enabled: props.open && teamId > 0,
    placeholderData: (previousData) => previousData,
  })
  const tokens = tokensData?.items ?? []
  const total = tokensData?.total ?? 0
  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE))

  const projectNames = useMemo(() => {
    const map = new Map<number, string>()
    for (const project of projects) {
      map.set(project.id, getTenantDisplayName(project))
    }
    return map
  }, [projects])

  const projectFilterOptions = useMemo(
    () => [
      { value: '0', label: t('All projects') },
      ...projects.map((project) => ({
        value: String(project.id),
        label: getTenantDisplayName(project),
      })),
    ],
    [projects, t]
  )

  const resolveProjectName = (projectId: number) => {
    if (projectId <= 0) return '-'
    return (
      projectNames.get(projectId) || t('Project #{{id}}', { id: projectId })
    )
  }

  const handleOpenChange = (nextOpen: boolean) => {
    if (!nextOpen) {
      setPage(1)
      setProjectFilter(0)
      setDeleteTarget(null)
    }
    props.onOpenChange(nextOpen)
  }

  const handleCopy = async (token: TeamToken) => {
    setCopyingId(token.id)
    try {
      const result = await fetchTokenKey(token.id)
      if (!result.success || !result.data?.key) {
        handleServerError(result, t(TENANT_ERROR_MESSAGES.UNEXPECTED))
        return
      }
      const didCopy = await copyToClipboard(`sk-${result.data.key}`)
      if (didCopy) {
        toast.success(t(TENANT_SUCCESS_MESSAGES.KEY_COPIED))
      } else {
        toast.error(t('Failed to copy'))
      }
    } catch (error) {
      handleServerError(error, t(TENANT_ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setCopyingId(null)
    }
  }

  const handleToggleStatus = async (token: TeamToken) => {
    if (
      token.status !== API_KEY_STATUS.ENABLED &&
      token.status !== API_KEY_STATUS.DISABLED
    ) {
      return
    }
    const nextStatus =
      token.status === API_KEY_STATUS.ENABLED
        ? API_KEY_STATUS.DISABLED
        : API_KEY_STATUS.ENABLED
    setUpdatingId(token.id)
    try {
      const result = await updateApiKeyStatus(token.id, nextStatus)
      if (result.success) {
        toast.success(
          t(
            nextStatus === API_KEY_STATUS.ENABLED
              ? KEY_SUCCESS_MESSAGES.API_KEY_ENABLED
              : KEY_SUCCESS_MESSAGES.API_KEY_DISABLED
          )
        )
        await refetch()
        props.onChanged?.()
      } else {
        handleServerError(result, t(KEY_ERROR_MESSAGES.STATUS_UPDATE_FAILED))
      }
    } catch (error) {
      handleServerError(error, t(KEY_ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setUpdatingId(null)
    }
  }

  const handleDelete = async () => {
    if (!deleteTarget) return
    setIsDeleting(true)
    try {
      const result = await deleteApiKey(deleteTarget.id)
      if (result.success) {
        toast.success(t(KEY_SUCCESS_MESSAGES.API_KEY_DELETED))
        const wasLastOnPage = tokens.length <= 1
        setDeleteTarget(null)
        if (page > 1 && wasLastOnPage) {
          setPage(page - 1)
        } else {
          await refetch()
        }
        props.onChanged?.()
      } else {
        handleServerError(result, t(KEY_ERROR_MESSAGES.DELETE_FAILED))
      }
    } catch (error) {
      handleServerError(error, t(KEY_ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setIsDeleting(false)
    }
  }

  const columns: StaticDataTableColumn<TeamToken>[] = [
    {
      id: 'name',
      header: t('Name'),
      cell: (token) => <span className='font-medium'>{token.name}</span>,
    },
    {
      id: 'status',
      header: t('Status'),
      cell: (token) => {
        const config = API_KEY_STATUSES[token.status]
        if (!config) return null
        return (
          <StatusBadge
            label={t(config.label)}
            variant={config.variant}
            copyable={false}
            className='-ml-1.5'
          />
        )
      },
    },
    {
      id: 'project',
      header: t('Project'),
      cell: (token) => (
        <span className='text-sm'>{resolveProjectName(token.project_id)}</span>
      ),
    },
    {
      id: 'type',
      header: t('Service Account'),
      cell: (token) =>
        token.is_service_account ? (
          <StatusBadge
            label={t('Service Account')}
            variant='info'
            copyable={false}
            className='-ml-1.5'
          />
        ) : (
          <span className='text-muted-foreground text-sm'>-</span>
        ),
    },
    {
      id: 'key',
      header: t('Key'),
      cell: (token) => (
        <div className='flex items-center gap-1'>
          <span className='max-w-[220px] truncate font-mono text-xs'>
            sk-{token.key}
          </span>
          <Button
            variant='ghost'
            size='icon-xs'
            aria-label={t('Copy API key')}
            disabled={copyingId === token.id}
            onClick={() => {
              void handleCopy(token)
            }}
          >
            <Copy />
          </Button>
        </div>
      ),
    },
    {
      id: 'quota',
      header: t('Quota'),
      cell: (token) => (
        <span className='text-sm tabular-nums'>
          {token.unlimited_quota
            ? t('Unlimited')
            : formatQuotaWithCurrency(token.remain_quota, {
                abbreviate: false,
              })}
        </span>
      ),
    },
    {
      id: 'actions',
      header: '',
      className: 'w-24 text-right',
      cell: (token) => {
        // 团队密钥列表仅返回服务账号密钥，管理员对可启用/禁用状态的密钥均可操作。
        const canToggle =
          token.status === API_KEY_STATUS.ENABLED ||
          token.status === API_KEY_STATUS.DISABLED
        const isEnabled = token.status === API_KEY_STATUS.ENABLED
        return (
          <div className='flex justify-end gap-1'>
            {canToggle ? (
              <Button
                variant='ghost'
                size='icon-sm'
                aria-label={isEnabled ? t('Disable') : t('Enable')}
                disabled={updatingId === token.id}
                onClick={() => {
                  void handleToggleStatus(token)
                }}
              >
                <Power />
              </Button>
            ) : null}
            <Button
              variant='ghost'
              size='icon-sm'
              aria-label={t('Delete')}
              onClick={() => setDeleteTarget(token)}
            >
              <Trash2 />
            </Button>
          </div>
        )
      },
    },
  ]

  return (
    <>
      <Dialog
        open={props.open}
        onOpenChange={handleOpenChange}
        title={t('Team API keys')}
        description={
          props.team
            ? t('API keys belonging to {{name}}.', {
                name: getTenantDisplayName(props.team),
              })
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
          <div className='flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between'>
            <div className='flex items-center gap-2'>
              <span className='text-muted-foreground text-sm'>
                {t('Project')}
              </span>
              <Combobox
                options={projectFilterOptions}
                value={String(projectFilter)}
                onValueChange={(value) => {
                  setProjectFilter(Number(value) || 0)
                  setPage(1)
                }}
                className='w-56'
                aria-label={t('Filter by project')}
              />
            </div>
            <span className='text-muted-foreground text-sm'>
              {t('{{count}} API keys', { count: total })}
            </span>
          </div>
          <StaticDataTable
            columns={columns}
            data={tokens}
            getRowKey={(token) => token.id}
            empty={isLoading ? false : tokens.length === 0}
            emptyContent={
              isLoading ? t('Loading...') : t('No API keys found for this team')
            }
          />
          <div className='flex items-center justify-between gap-2'>
            <span className='text-muted-foreground text-sm'>
              {t('Page {{page}} of {{total}}', {
                page: Math.min(page, totalPages),
                total: totalPages,
              })}
            </span>
            <div className='flex gap-2'>
              <Button
                variant='outline'
                size='sm'
                disabled={page <= 1}
                onClick={() => setPage((current) => Math.max(1, current - 1))}
              >
                {t('Previous')}
              </Button>
              <Button
                variant='outline'
                size='sm'
                disabled={page >= totalPages}
                onClick={() =>
                  setPage((current) => Math.min(totalPages, current + 1))
                }
              >
                {t('Next')}
              </Button>
            </div>
          </div>
        </div>
      </Dialog>
      <ConfirmDialog
        destructive
        open={!!deleteTarget}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null)
        }}
        title={t('Delete API key')}
        desc={
          deleteTarget
            ? t('Delete API key {{name}}? This action cannot be undone.', {
                name: deleteTarget.name,
              })
            : ''
        }
        confirmText={t('Delete')}
        isLoading={isDeleting}
        handleConfirm={() => {
          void handleDelete()
        }}
      />
    </>
  )
}
