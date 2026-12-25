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
import type { TFunction } from 'i18next'

import type { ResourceScopeType } from '../types'

export const RESOURCE_SCOPE = {
  PUBLIC: 'public',
  ORGANIZATION: 'organization',
  TEAM: 'team',
  PROJECT: 'project',
} as const

// normalizeResourceScope 把后端返回值归一化为合法归属范围，空值与未知值视为公共。
export function normalizeResourceScope(
  scope?: string | null
): ResourceScopeType {
  const normalized = (scope ?? '').trim().toLowerCase()
  if (normalized === RESOURCE_SCOPE.ORGANIZATION) {
    return RESOURCE_SCOPE.ORGANIZATION
  }
  if (normalized === RESOURCE_SCOPE.TEAM) return RESOURCE_SCOPE.TEAM
  if (normalized === RESOURCE_SCOPE.PROJECT) return RESOURCE_SCOPE.PROJECT
  return RESOURCE_SCOPE.PUBLIC
}

// normalizeOwnerId 公共归属固定为 0，其余归属保留正数 owner_id。
export function normalizeOwnerId(
  scope?: string | null,
  ownerId?: number | null
): number {
  if (normalizeResourceScope(scope) === RESOURCE_SCOPE.PUBLIC) return 0
  const parsed = Number(ownerId ?? 0)
  if (!Number.isFinite(parsed) || parsed <= 0) return 0
  return Math.trunc(parsed)
}

// getResourceScopeLabel 返回归属范围的本地化名称。
export function getResourceScopeLabel(
  scope: string | null | undefined,
  t: TFunction
): string {
  const normalized = normalizeResourceScope(scope)
  if (normalized === RESOURCE_SCOPE.ORGANIZATION) return t('Organization')
  if (normalized === RESOURCE_SCOPE.TEAM) return t('Team')
  if (normalized === RESOURCE_SCOPE.PROJECT) return t('Project')
  return t('Public')
}

// getResourceScopeOptions 返回可选归属范围；全局管理员仅能选择公共与组织归属，
// 团队和项目属于组织内部资源，由组织内管理者维护。
export function getResourceScopeOptions(t: TFunction, isAdmin: boolean) {
  const organizationOption = {
    label: t('Organization'),
    value: RESOURCE_SCOPE.ORGANIZATION,
  }
  if (isAdmin) {
    return [
      { label: t('Public'), value: RESOURCE_SCOPE.PUBLIC },
      organizationOption,
    ]
  }
  return [
    organizationOption,
    { label: t('Team'), value: RESOURCE_SCOPE.TEAM },
    { label: t('Project'), value: RESOURCE_SCOPE.PROJECT },
  ]
}

// canManageResourceScope 判断当前用户是否可修改该资源：公共资源仅全局管理员可管理，
// 组织归属由全局管理员与组织管理者管理，团队、项目归属由对应租户管理者管理，
// 全局管理员不参与管理；租户范围资源由后端校验对应的租户管理权限。
export function canManageResourceScope(
  scope: string | null | undefined,
  isAdmin: boolean
): boolean {
  const normalized = normalizeResourceScope(scope)
  if (normalized === RESOURCE_SCOPE.PUBLIC) return isAdmin
  if (isAdmin) return normalized === RESOURCE_SCOPE.ORGANIZATION
  return true
}

// isResourceScopeOwnerMissing 判断非公共归属是否缺少归属实体。
export function isResourceScopeOwnerMissing(
  scope: string | null | undefined,
  ownerId?: number | null
): boolean {
  return (
    normalizeResourceScope(scope) !== RESOURCE_SCOPE.PUBLIC &&
    normalizeOwnerId(scope, ownerId) <= 0
  )
}
