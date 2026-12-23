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
import { useState } from 'react'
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

import { getOrganizationTokens } from '../api'
import { TENANT_ERROR_MESSAGES, TENANT_SUCCESS_MESSAGES } from '../constants'
import { getTenantDisplayName } from '../lib/tenant-display'
import type { TeamToken } from '../types'

const PAGE_SIZE = 10

type OrganizationTokensDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  organization: {
    id: number
    name: string
    display_name?: string
  } | null
  onChanged?: () => void
}

export function OrganizationTokensDialog(props: OrganizationTokensDialogProps) {
  const { t } = useTranslation()
  const organizationId = props.organization?.id ?? 0
  const [page, setPage] = useState(1)
  const [deleteTarget, setDeleteTarget] = useState<TeamToken | null>(null)
  const [isDeleting, setIsDeleting] = useState(false)
  const [copyingId, setCopyingId] = useState<number | null>(null)
  const [updatingId, setUpdatingId] = useState<number | null>(null)

  const {
    data: tokensData,
    isLoading,
    refetch,
  } = useQuery({
    queryKey: ['organization-tokens', organizationId, page],
    queryFn: async () => {
      const result = await getOrganizationTokens(organizationId, {
        p: page,
        page_size: PAGE_SIZE,
      })
      if (!result.success) {
        throw createServerError(
          result,
          t(TENANT_ERROR_MESSAGES.ORGANIZATION_TOKENS_LOAD_FAILED)
        )
      }
      return {
        items: Array.isArray(result.data?.items) ? result.data.items : [],
        total: result.data?.total ?? 0,
      }
    },
    enabled: props.open && organizationId > 0,
    placeholderData: (previousData) => previousData,
  })
  const tokens = tokensData?.items ?? []
  const total = tokensData?.total ?? 0
  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE))

  const handleOpenChange = (nextOpen: boolean) => {
    if (!nextOpen) {
      setPage(1)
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
        // 组织密钥列表仅返回服务账号密钥，管理员对可启用/禁用状态的密钥均可操作。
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
        title={t('Organization API keys')}
        description={
          props.organization
            ? t('API keys belonging to {{name}}.', {
                name: getTenantDisplayName(props.organization),
              })
            : undefined
        }
        contentClassName='sm:max-w-4xl'
        footer={
          <Button variant='outline' onClick={() => handleOpenChange(false)}>
            {t('Close')}
          </Button>
        }
      >
        <div className='space-y-4'>
          <div className='flex items-center justify-end'>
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
              isLoading
                ? t('Loading...')
                : t('No API keys found for this organization')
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
