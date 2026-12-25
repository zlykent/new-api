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
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { BadgeListCell, TruncatedCell } from '@/components/data-table'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Tooltip,
  TooltipTrigger,
  TooltipContent,
} from '@/components/ui/tooltip'
import {
  useCanEditModelPricing,
  modelPricingScopeKey,
  normalizeModelPricingScope,
  useModelPricingAccess,
  type ModelPricingEntry,
} from '@/features/model-pricing/api'
import { modelPricingDisplay } from '@/features/model-pricing/pricing'
import { ModelPriceCell } from '@/features/pricing/components/model-price-cell'
import { ResourceScopeBadge } from '@/features/tenants/components/resource-scope-badge'
import {
  canManageResourceScope,
  normalizeResourceScope,
  RESOURCE_SCOPE,
} from '@/features/tenants/lib/resource-scope'
import {
  useDefaultResourceScopeTarget,
  useIsGlobalAdmin,
} from '@/features/tenants/lib/resource-scope-options'
import { canAccessTenantResources } from '@/lib/admin-permissions'
import { formatTimestampToDate } from '@/lib/format'
import { getLobeIcon } from '@/lib/lobe-icon'
import { useAuthStore } from '@/stores/auth-store'

import { getNameRuleConfig } from '../constants'
import { parseModelTags, formatEndpointsDisplay } from '../lib'
import { getModelChannelState } from '../lib/model-utils'
import type { Model, Vendor } from '../types'
import { DataTableRowActions } from './data-table-row-actions'
import { DescriptionCell } from './description-cell'
import { ModelSquareStatus } from './model-square-status'
import { useModels } from './models-provider'

const EMPTY_VENDORS: Vendor[] = []

// 表格定价快照按归属范围隔离，键为「范围键:模型名」或范围键。
export type ModelPricingTableSnapshot = {
  entries: Record<string, ModelPricingEntry>
  states: Record<string, 'loading' | 'error'>
}

export function useModelsColumns(
  vendors: Vendor[] = EMPTY_VENDORS,
  pricing?: ModelPricingTableSnapshot
): ColumnDef<Model>[] {
  const { t } = useTranslation()
  const isRoot = useCanEditModelPricing()
  const canManagePricing = useModelPricingAccess()
  const isAdmin = useIsGlobalAdmin()
  const canAccessTenant = useAuthStore((state) =>
    canAccessTenantResources(state.auth.user)
  )
  const defaultTarget = useDefaultResourceScopeTarget()
  // 非全局管理员存在可管理的组织、团队或项目时，可为公共模型保存自有参数。
  const canOverridePublic =
    !isAdmin && defaultTarget.scope !== RESOURCE_SCOPE.PUBLIC
  const { setCurrentRow, setOpen } = useModels()
  const vendorMap = useMemo(
    () => new Map(vendors.map((vendor) => [vendor.id, vendor])),
    [vendors]
  )
  return useMemo<ColumnDef<Model>[]>(() => {
    const rules = getNameRuleConfig(t)
    return [
      {
        id: 'select',
        header: ({ table }) => (
          <Checkbox
            checked={table.getIsAllPageRowsSelected()}
            indeterminate={table.getIsSomePageRowsSelected()}
            onCheckedChange={(value) =>
              table.toggleAllPageRowsSelected(Boolean(value))
            }
            aria-label={t('Select all')}
          />
        ),
        cell: ({ row }) => (
          <Checkbox
            checked={row.getIsSelected()}
            onCheckedChange={(value) => row.toggleSelected(Boolean(value))}
            aria-label={t('Select {{name}}', { name: row.original.model_name })}
          />
        ),
        size: 40,
        enableSorting: false,
        enableHiding: false,
      },
      {
        accessorKey: 'model_name',
        header: t('Model'),
        size: 310,
        minSize: 250,
        enableHiding: false,
        meta: { mobileTitle: true },
        cell: ({ row }) => {
          const model = row.original
          const vendor = vendorMap.get(model.vendor_id ?? 0)
          const iconKey = model.icon || vendor?.icon || model.model_name[0]
          const canManage =
            model.id === 0 || canManageResourceScope(model.owner_scope, isAdmin)
          // 公共模型的自定义参数可保存到当前用户可管理范围，不新建模型记录。
          const canEdit =
            canManage ||
            (canOverridePublic &&
              normalizeResourceScope(model.owner_scope) ===
                RESOURCE_SCOPE.PUBLIC)
          return (
            <div className='flex max-w-[320px] min-w-0 items-start gap-2.5 py-1'>
              <span className='mt-1 flex size-6 shrink-0 items-center justify-center'>
                {getLobeIcon(iconKey, 24)}
              </span>
              <div className='min-w-0 flex-1'>
                <div className='flex min-w-0 items-center gap-1'>
                  {canEdit ? (
                    <Button
                      variant='link'
                      className='text-foreground h-auto min-w-0 shrink justify-start p-0 font-mono text-sm'
                      title={model.model_name}
                      onClick={() => {
                        setCurrentRow(model)
                        setOpen('update-model')
                      }}
                    >
                      <span className='truncate'>{model.model_name}</span>
                    </Button>
                  ) : (
                    <span
                      className='min-w-0 truncate font-mono text-sm'
                      title={model.model_name}
                    >
                      {model.model_name}
                    </span>
                  )}
                  <CopyButton
                    value={model.model_name}
                    className='size-6 shrink-0'
                  />
                </div>
                <div className='text-muted-foreground mt-1 flex min-w-0 items-center gap-2 text-xs'>
                  <span className='truncate' title={vendor?.name}>
                    {model.id > 0
                      ? (vendor?.name ?? t('No vendor'))
                      : t('Missing metadata')}
                  </span>
                  {model.name_rule !== 0 && (
                    <span className='shrink-0'>
                      {rules[model.name_rule as 0 | 1 | 2 | 3]?.label} ·{' '}
                      {model.matched_count ?? 0}
                    </span>
                  )}
                </div>
              </div>
            </div>
          )
        },
      },
      {
        id: 'owner_scope',
        header: t('Resource scope'),
        size: 190,
        enableSorting: false,
        meta: { mobileHidden: true },
        cell: ({ row }) => (
          <ResourceScopeBadge
            ownerScope={row.original.owner_scope}
            ownerId={row.original.owner_id}
          />
        ),
      },
      {
        id: 'pricing',
        header: t('Pricing'),
        meta: { label: t('Pricing') },
        size: 225,
        enableSorting: false,
        cell: ({ row }) => {
          const model = row.original
          const scope = normalizeModelPricingScope({
            ownerScope: model.owner_scope,
            ownerId: model.owner_id,
          })
          const scopeKey = modelPricingScopeKey(scope)
          if (!canManagePricing(scope)) {
            return (
              <span className='text-muted-foreground text-xs'>
                {scope.ownerScope === RESOURCE_SCOPE.PUBLIC
                  ? t('Super admin')
                  : '—'}
              </span>
            )
          }
          if (model.name_rule !== 0) {
            return (
              <span className='text-muted-foreground text-xs'>
                {t('Per matched model')}
              </span>
            )
          }
          const pricingState = pricing?.states[scopeKey]
          if (pricingState) {
            return (
              <span className='text-muted-foreground text-xs'>
                {pricingState === 'error'
                  ? t('Failed to load model pricing')
                  : t('Loading...')}
              </span>
            )
          }
          const entry = pricing?.entries[`${scopeKey}:${model.model_name}`]
          return (
            <Button
              variant='ghost'
              className='h-auto w-full max-w-full min-w-0 justify-start px-0 py-1 text-left font-normal hover:bg-transparent'
              aria-label={t('View pricing for {{model}}', {
                model: model.model_name,
              })}
              onClick={() => {
                setCurrentRow(model)
                setOpen('price-model')
              }}
            >
              <ModelPriceCell
                model={modelPricingDisplay(
                  entry ?? {
                    model_name: model.model_name,
                    effective: {},
                  }
                )}
                options={{ tokenUnit: 'M' }}
                showExpression={false}
              />
            </Button>
          )
        },
      },
      {
        accessorKey: 'square_state',
        header: t('Model square visibility'),
        size: 115,
        enableSorting: false,
        meta: { mobileBadge: true },
        cell: ({ row }) => <ModelSquareStatus model={row.original} />,
      },
      {
        id: 'connections',
        header: t('Channels and groups'),
        size: 180,
        enableSorting: false,
        cell: ({ row }) => {
          const state = getModelChannelState(row.original)
          return (
            <div className='min-w-0 text-sm'>
              <Tooltip>
                <TooltipTrigger
                  render={
                    <span
                      tabIndex={0}
                      title={t(state.description)}
                      aria-description={t(state.description)}
                      className='block whitespace-normal sm:truncate'
                    />
                  }
                >
                  {t('Channels {{channels}} · Groups {{groups}}', {
                    channels: row.original.bound_channels?.length ?? 0,
                    groups: row.original.enable_groups?.length ?? 0,
                  })}
                </TooltipTrigger>
                <TooltipContent role='tooltip'>
                  {t(state.description)}
                </TooltipContent>
              </Tooltip>
            </div>
          )
        },
      },
      {
        accessorKey: 'tags',
        header: t('Tags'),
        size: 180,
        enableSorting: false,
        meta: { mobileHidden: true },
        cell: ({ row }) => (
          <BadgeListCell
            expandable
            max={1}
            items={parseModelTags(row.original.tags ?? '').map((tag) => (
              <StatusBadge key={tag} label={tag} variant='neutral' size='sm' />
            ))}
          />
        ),
      },
      {
        accessorKey: 'sync_official',
        header: () => (
          <TruncatedCell className='max-w-[120px]'>
            {t('Sync policy')}
          </TruncatedCell>
        ),
        size: 145,
        enableSorting: false,
        meta: { mobileHidden: true, label: t('Sync policy') },
        cell: ({ row }) => (
          <TruncatedCell className='text-muted-foreground max-w-[120px] text-sm'>
            {row.original.id > 0 &&
              (row.original.sync_official
                ? t('Allow updates')
                : t('Keep local'))}
            {!row.original.id && '—'}
          </TruncatedCell>
        ),
      },
      {
        id: 'actions',
        header: t('Actions'),
        enableSorting: false,
        enableHiding: false,
        size: isRoot || canAccessTenant ? 170 : 105,
        cell: ({ row }) => <DataTableRowActions row={row} />,
      },
      {
        accessorKey: 'status',
        header: t('Display policy'),
        enableHiding: false,
        enableSorting: false,
        cell: ({ row }) =>
          row.original.status === 1 ? t('Allowed') : t('Not listed'),
      },
      {
        accessorKey: 'id',
        header: t('ID'),
        cell: ({ row }) => row.original.id || '—',
        size: 65,
        meta: { mobileHidden: true },
      },
      {
        accessorKey: 'vendor_id',
        header: t('Vendor'),
        size: 150,
        enableSorting: false,
        cell: ({ row }) => (
          <TruncatedCell>
            {vendorMap.get(row.original.vendor_id ?? 0)?.name ?? '—'}
          </TruncatedCell>
        ),
        meta: { mobileHidden: true },
      },
      {
        accessorKey: 'name_rule',
        header: t('Match Type'),
        size: 100,
        enableSorting: false,
        cell: ({ row }) =>
          rules[row.original.name_rule as 0 | 1 | 2 | 3]?.label,
        meta: { mobileHidden: true },
      },
      {
        accessorKey: 'description',
        header: t('Description'),
        size: 180,
        enableSorting: false,
        cell: ({ row }) => (
          <DescriptionCell
            modelName={row.original.model_name}
            description={row.original.description ?? ''}
          />
        ),
        meta: { mobileHidden: true },
      },
      {
        accessorKey: 'endpoints',
        header: t('Custom endpoints'),
        size: 180,
        enableSorting: false,
        cell: ({ row }) => (
          <BadgeListCell
            expandable
            expandLabel={t('Supported endpoints')}
            items={formatEndpointsDisplay(row.original.endpoints ?? '').map(
              (endpoint) => (
                <StatusBadge
                  key={endpoint}
                  label={endpoint}
                  variant='neutral'
                />
              )
            )}
          />
        ),
        meta: { mobileHidden: true },
      },
      {
        accessorKey: 'created_time',
        header: t('Created'),
        size: 160,
        cell: ({ row }) =>
          row.original.id
            ? formatTimestampToDate(row.original.created_time)
            : '—',
        meta: { mobileHidden: true },
      },
      {
        accessorKey: 'updated_time',
        header: t('Updated'),
        size: 160,
        cell: ({ row }) =>
          row.original.id
            ? formatTimestampToDate(row.original.updated_time)
            : '—',
        meta: { mobileHidden: true },
      },
    ]
  }, [
    t,
    isRoot,
    canAccessTenant,
    canManagePricing,
    isAdmin,
    vendorMap,
    pricing,
    canOverridePublic,
    setCurrentRow,
    setOpen,
  ])
}
