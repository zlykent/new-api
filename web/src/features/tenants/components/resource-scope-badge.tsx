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
import { useTranslation } from 'react-i18next'

import { StatusBadge, type StatusVariant } from '@/components/status-badge'
import { cn } from '@/lib/utils'

import {
  getResourceScopeLabel,
  normalizeOwnerId,
  normalizeResourceScope,
  RESOURCE_SCOPE,
} from '../lib/resource-scope'
import { useResourceScopeOwnerLabel } from '../lib/resource-scope-options'
import type { ResourceScopeType } from '../types'

const SCOPE_BADGE_VARIANT: Record<ResourceScopeType, StatusVariant> = {
  public: 'neutral',
  organization: 'blue',
  team: 'cyan',
  project: 'purple',
}

type ResourceScopeBadgeProps = {
  ownerScope?: string | null
  ownerId?: number
  className?: string
}

// ResourceScopeBadge 展示资源归属范围与归属实体名称。
export function ResourceScopeBadge(props: ResourceScopeBadgeProps) {
  const { t } = useTranslation()
  const scope = normalizeResourceScope(props.ownerScope)
  const ownerId = normalizeOwnerId(scope, props.ownerId)
  const ownerLabel = useResourceScopeOwnerLabel(scope, ownerId)

  if (scope === RESOURCE_SCOPE.PUBLIC) {
    return (
      <StatusBadge
        label={t('Public')}
        variant={SCOPE_BADGE_VARIANT.public}
        size='sm'
        copyable={false}
        className={cn('-ml-1.5', props.className)}
      />
    )
  }

  if (ownerId <= 0) {
    return <span className='text-muted-foreground text-sm'>-</span>
  }

  return (
    <div className={cn('flex min-w-0 items-center gap-1.5', props.className)}>
      <StatusBadge
        label={getResourceScopeLabel(scope, t)}
        variant={SCOPE_BADGE_VARIANT[scope]}
        size='sm'
        copyable={false}
        className='shrink-0'
      />
      <span className='min-w-0 truncate text-sm' title={ownerLabel}>
        {ownerLabel}
      </span>
    </div>
  )
}
