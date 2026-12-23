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
import { Combobox as ComboboxPrimitive } from '@base-ui/react'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import {
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
  useComboboxAnchor,
} from '@/components/ui/combobox'
import { useDebounce } from '@/hooks/use-debounce'
import { createServerError } from '@/lib/server-error-message'
import { cn } from '@/lib/utils'

import {
  searchOrganizationUserCandidates,
  searchProjectUserCandidates,
  searchTeamUserCandidates,
} from '../api'
import { getTenantUserLabel } from '../lib/tenant-display'
import type { TenantUserBrief } from '../types'

type TenantUserPickerProps = {
  // 候选范围：projectId、teamId、organizationId 按优先级决定查询使用的租户接口
  organizationId?: number
  teamId?: number
  projectId?: number
  // excludeMembers 为 true 时后端排除已有成员；excludeUserIds 额外在本地排除这些用户
  excludeMembers?: boolean
  excludeUserIds?: number[]
  value: TenantUserBrief | null
  onValueChange: (user: TenantUserBrief | null) => void
  id?: string
  disabled?: boolean
  className?: string
  'aria-label'?: string
}

export function TenantUserPicker(props: TenantUserPickerProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const debouncedSearch = useDebounce(search.trim(), 250)
  const anchor = useComboboxAnchor()

  const projectId = props.projectId && props.projectId > 0 ? props.projectId : 0
  const teamId = props.teamId && props.teamId > 0 ? props.teamId : 0
  const scopeId = projectId || teamId || (props.organizationId ?? 0)
  let scopeKind: 'project' | 'team' | 'organization' = 'organization'
  if (projectId > 0) {
    scopeKind = 'project'
  } else if (teamId > 0) {
    scopeKind = 'team'
  }
  const excludeMembers = props.excludeMembers === true
  const excludedIds = [
    ...new Set((props.excludeUserIds ?? []).filter((id) => id > 0)),
  ]
  const excludedKey = excludedIds.sort((a, b) => a - b).join(',')

  const { data: candidates = [], isFetching } = useQuery({
    queryKey: [
      'tenant-user-candidates',
      scopeKind,
      scopeId,
      debouncedSearch,
      excludeMembers ? 'exclude-members' : 'all',
      excludedKey,
    ],
    queryFn: async () => {
      let result
      if (scopeKind === 'project') {
        result = await searchProjectUserCandidates(
          scopeId,
          debouncedSearch,
          excludeMembers
        )
      } else if (scopeKind === 'team') {
        result = await searchTeamUserCandidates(
          scopeId,
          debouncedSearch,
          excludeMembers
        )
      } else {
        result = await searchOrganizationUserCandidates(
          scopeId,
          debouncedSearch,
          excludeMembers
        )
      }
      if (!result.success) {
        throw createServerError(result, t('Failed to load users'))
      }
      return Array.isArray(result.data) ? result.data : []
    },
    enabled: open && scopeId > 0,
    staleTime: 30_000,
    placeholderData: (previousData) => previousData,
  })

  const excludedIdSet = new Set(excludedIds)
  const visibleCandidates = candidates.filter(
    (user) => !excludedIdSet.has(user.id)
  )
  const displayValue = props.value ? getTenantUserLabel(props.value) : ''

  return (
    <ComboboxPrimitive.Root
      items={visibleCandidates}
      value={props.value}
      disabled={props.disabled}
      open={open && !props.disabled}
      inputValue={open ? search : displayValue}
      onInputValueChange={(value, details) => {
        if (details.reason === 'input-change') setSearch(value)
      }}
      onOpenChange={(nextOpen, details) => {
        setOpen(nextOpen)
        if (details.reason !== 'input-change') setSearch('')
      }}
      onValueChange={(user) => props.onValueChange(user ?? null)}
      filter={null}
      isItemEqualToValue={(item, value) => item.id === value.id}
    >
      <div ref={anchor} className={cn('min-w-0', props.className)}>
        <ComboboxInput
          id={props.id}
          disabled={props.disabled}
          aria-label={props['aria-label']}
          placeholder={t('Search by username, email, or ID')}
          triggerAriaLabel={props['aria-label'] ?? t('Open')}
          className='h-full min-h-8 w-full'
        />
      </div>
      <ComboboxContent anchor={anchor}>
        <ComboboxEmpty>
          {isFetching ? t('Loading...') : t('No users found')}
        </ComboboxEmpty>
        <ComboboxList>
          {(user: TenantUserBrief) => (
            <ComboboxItem key={user.id} value={user}>
              <span className='flex min-w-0 flex-col'>
                <span className='truncate'>{getTenantUserLabel(user)}</span>
                <span className='text-muted-foreground truncate text-xs'>
                  {[`#${user.id}`, user.username, user.email]
                    .filter(Boolean)
                    .join(' · ')}
                </span>
              </span>
            </ComboboxItem>
          )}
        </ComboboxList>
      </ComboboxContent>
    </ComboboxPrimitive.Root>
  )
}
