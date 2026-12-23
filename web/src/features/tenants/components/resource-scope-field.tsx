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
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { Combobox } from '@/components/ui/combobox'
import { cn } from '@/lib/utils'

import {
  getResourceScopeLabel,
  getResourceScopeOptions,
  normalizeOwnerId,
  normalizeResourceScope,
  RESOURCE_SCOPE,
} from '../lib/resource-scope'
import {
  useIsGlobalAdmin,
  useOrganizationScopeData,
  useProjectScopeData,
  useTeamScopeData,
} from '../lib/resource-scope-options'
import type { ResourceScopeType } from '../types'

type ResourceScopeFieldProps = {
  scope?: string | null
  ownerId?: number | null
  onScopeChange: (scope: ResourceScopeType) => void
  onOwnerIdChange: (ownerId: number) => void
  disabled?: boolean
  idPrefix?: string
  className?: string
}

// ResourceScopeField 提供资源归属范围与归属实体的联动选择。
export function ResourceScopeField(props: ResourceScopeFieldProps) {
  const { t } = useTranslation()
  const isAdmin = useIsGlobalAdmin()
  const scope = normalizeResourceScope(props.scope)
  const ownerId = normalizeOwnerId(scope, props.ownerId)

  const organizationData = useOrganizationScopeData(
    scope === RESOURCE_SCOPE.ORGANIZATION
  )
  const teamData = useTeamScopeData(scope === RESOURCE_SCOPE.TEAM)
  const projectData = useProjectScopeData(scope === RESOURCE_SCOPE.PROJECT)
  const ownerOptions = useMemo(() => {
    if (scope === RESOURCE_SCOPE.ORGANIZATION) return organizationData.options
    if (scope === RESOURCE_SCOPE.TEAM) return teamData.options
    if (scope === RESOURCE_SCOPE.PROJECT) return projectData.options
    return []
  }, [organizationData.options, projectData.options, scope, teamData.options])

  const scopeOptions = useMemo(() => {
    const options = getResourceScopeOptions(t, isAdmin)
    if (options.some((option) => option.value === scope)) return options
    // 当前归属不在可选项中时保留只读展示项，避免输入框露出原始值。
    return [
      ...options,
      { label: getResourceScopeLabel(scope, t), value: scope },
    ]
  }, [isAdmin, scope, t])

  const resolvedOwnerOptions = useMemo(() => {
    if (scope === RESOURCE_SCOPE.PUBLIC) return []
    if (
      ownerId > 0 &&
      !ownerOptions.some((option) => option.value === String(ownerId))
    ) {
      let fallbackLabel = t('Project #{{id}}', { id: ownerId })
      if (scope === RESOURCE_SCOPE.ORGANIZATION) {
        fallbackLabel = t('Organization #{{id}}', { id: ownerId })
      } else if (scope === RESOURCE_SCOPE.TEAM) {
        fallbackLabel = t('Team #{{id}}', { id: ownerId })
      }
      return [...ownerOptions, { value: String(ownerId), label: fallbackLabel }]
    }
    return ownerOptions
  }, [ownerId, ownerOptions, scope, t])

  const idPrefix = props.idPrefix ?? 'resource-scope'
  const scopeInputId = `${idPrefix}-scope`
  const ownerInputId = `${idPrefix}-owner`

  const ownerLabel = getResourceScopeLabel(scope, t)
  let ownerPlaceholder = t('Select project')
  if (scope === RESOURCE_SCOPE.ORGANIZATION) {
    ownerPlaceholder = t('Select organization')
  } else if (scope === RESOURCE_SCOPE.TEAM) {
    ownerPlaceholder = t('Select team')
  }

  const handleScopeChange = (value: string | null) => {
    const nextScope = normalizeResourceScope(value)
    if (nextScope === scope) return
    props.onScopeChange(nextScope)
    props.onOwnerIdChange(0)
  }

  return (
    <div className={cn('grid gap-3 sm:grid-cols-2', props.className)}>
      <div className='space-y-1'>
        <label htmlFor={scopeInputId} className='text-sm font-medium'>
          {t('Resource scope')}
        </label>
        <Combobox
          id={scopeInputId}
          options={scopeOptions}
          value={scope}
          onValueChange={handleScopeChange}
          disabled={props.disabled}
          aria-label={t('Resource scope')}
        />
      </div>
      {scope !== RESOURCE_SCOPE.PUBLIC && (
        <div className='space-y-1'>
          <label htmlFor={ownerInputId} className='text-sm font-medium'>
            {ownerLabel}
          </label>
          <Combobox
            id={ownerInputId}
            options={resolvedOwnerOptions}
            value={ownerId > 0 ? String(ownerId) : ''}
            onValueChange={(value) => props.onOwnerIdChange(Number(value) || 0)}
            placeholder={ownerPlaceholder}
            searchPlaceholder={ownerPlaceholder}
            disabled={props.disabled}
            aria-label={ownerLabel}
          />
        </div>
      )}
    </div>
  )
}
