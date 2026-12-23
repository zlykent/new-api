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
import { useEffect, useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { ROLE } from '@/lib/roles'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import { getOrganizations, getProjects, getTeams } from '../api'
import { ORGANIZATION_ROLE } from '../constants'
import type {
  Organization,
  Project,
  ResourceScopeType,
  TeamResponse,
} from '../types'
import { fetchAllPages } from './fetch-all-pages'
import { RESOURCE_SCOPE, normalizeResourceScope } from './resource-scope'
import { getTenantDisplayName } from './tenant-display'

export type ScopeOwnerOption = {
  value: string
  label: string
}

// useIsGlobalAdmin 判断当前登录用户是否为全局管理员。
export function useIsGlobalAdmin(): boolean {
  return useAuthStore((state) => (state.auth.user?.role ?? 0) >= ROLE.ADMIN)
}

// useDefaultResourceScope 为非全局管理员选择可用的默认归属范围，全局管理员默认公共。
export function useDefaultResourceScope(): ResourceScopeType {
  const isAdmin = useIsGlobalAdmin()
  const organizationData = useOrganizationScopeData(!isAdmin)
  const teamData = useTeamScopeData(!isAdmin)
  const projectData = useProjectScopeData(!isAdmin)
  if (isAdmin) return RESOURCE_SCOPE.PUBLIC
  if (organizationData.options.length > 0) return RESOURCE_SCOPE.ORGANIZATION
  if (teamData.options.length > 0) return RESOURCE_SCOPE.TEAM
  if (projectData.options.length > 0) return RESOURCE_SCOPE.PROJECT
  return RESOURCE_SCOPE.PUBLIC
}

// useApplyDefaultResourceScope 在新建资源表单中应用异步解析出的默认归属范围，
// 仅在当前仍为公共默认值时替换，避免覆盖用户手动选择。
export function useApplyDefaultResourceScope(options: {
  active: boolean
  defaultScope: ResourceScopeType
  scope: string | null | undefined
  onApply: (scope: ResourceScopeType) => void
}) {
  const { active, defaultScope, scope, onApply } = options
  useEffect(() => {
    if (!active) return
    if (defaultScope === RESOURCE_SCOPE.PUBLIC) return
    if (normalizeResourceScope(scope) !== RESOURCE_SCOPE.PUBLIC) return
    onApply(defaultScope)
  }, [active, defaultScope, onApply, scope])
}

function toOwnerOptions(
  items: { id: number; label: string }[]
): ScopeOwnerOption[] {
  return items.map((item) => ({ value: String(item.id), label: item.label }))
}

// useOrganizationScopeData 加载可见组织，并仅保留当前用户可管理的组织选项。
export function useOrganizationScopeData(enabled = true) {
  const isAdmin = useIsGlobalAdmin()
  const { data } = useQuery({
    queryKey: ['tenant-organizations-options'],
    queryFn: async () =>
      requireServerSuccess(
        await fetchAllPages((p) => getOrganizations({ page_size: 100, p }))
      ),
    enabled,
    staleTime: 0,
  })
  const organizations = useMemo<Organization[]>(() => {
    const items = data?.data?.items
    return Array.isArray(items) ? items : []
  }, [data])
  const options = useMemo(() => {
    const manageable = organizations.filter(
      (organization) =>
        isAdmin || organization.my_role === ORGANIZATION_ROLE.ADMIN
    )
    return toOwnerOptions(
      manageable.map((organization) => ({
        id: organization.id,
        label: getTenantDisplayName(organization),
      }))
    )
  }, [isAdmin, organizations])
  return { organizations, options }
}

// useTeamScopeData 加载可见团队选项。
export function useTeamScopeData(enabled = true) {
  const { data } = useQuery({
    queryKey: ['tenant-teams-options'],
    queryFn: async () =>
      requireServerSuccess(
        await fetchAllPages((p) => getTeams({ page_size: 100, p }))
      ),
    enabled,
    staleTime: 0,
  })
  const teams = useMemo<TeamResponse[]>(() => {
    const items = data?.data?.items
    return Array.isArray(items) ? items : []
  }, [data])
  const options = useMemo(
    () =>
      toOwnerOptions(
        teams.map((team) => ({
          id: team.id,
          label: getTenantDisplayName(team),
        }))
      ),
    [teams]
  )
  return { teams, options }
}

// useProjectScopeData 加载可见项目选项。
export function useProjectScopeData(enabled = true) {
  const { data } = useQuery({
    queryKey: ['tenant-projects-options'],
    queryFn: async () =>
      requireServerSuccess(
        await fetchAllPages((p) => getProjects({ page_size: 100, p }))
      ),
    enabled,
    staleTime: 0,
  })
  const projects = useMemo<Project[]>(() => {
    const items = data?.data?.items
    return Array.isArray(items) ? items : []
  }, [data])
  const options = useMemo(
    () =>
      toOwnerOptions(
        projects.map((project) => ({
          id: project.id,
          label: getTenantDisplayName(project),
        }))
      ),
    [projects]
  )
  return { projects, options }
}

// useResourceScopeOwnerLabel 解析归属实体名称，实体未加载时回退为带 ID 的占位名称。
export function useResourceScopeOwnerLabel(
  scope: string | null | undefined,
  ownerId: number | undefined
): string {
  const { t } = useTranslation()
  const normalizedScope = normalizeResourceScope(scope)
  const normalizedId = ownerId && ownerId > 0 ? Math.trunc(ownerId) : 0

  const organizationQuery = useQuery({
    queryKey: ['tenant-organizations-options'],
    queryFn: async () =>
      requireServerSuccess(
        await fetchAllPages((p) => getOrganizations({ page_size: 100, p }))
      ),
    enabled:
      normalizedScope === RESOURCE_SCOPE.ORGANIZATION && normalizedId > 0,
    staleTime: 0,
  })
  const teamQuery = useQuery({
    queryKey: ['tenant-teams-options'],
    queryFn: async () =>
      requireServerSuccess(
        await fetchAllPages((p) => getTeams({ page_size: 100, p }))
      ),
    enabled: normalizedScope === RESOURCE_SCOPE.TEAM && normalizedId > 0,
    staleTime: 0,
  })
  const projectQuery = useQuery({
    queryKey: ['tenant-projects-options'],
    queryFn: async () =>
      requireServerSuccess(
        await fetchAllPages((p) => getProjects({ page_size: 100, p }))
      ),
    enabled: normalizedScope === RESOURCE_SCOPE.PROJECT && normalizedId > 0,
    staleTime: 0,
  })

  if (normalizedScope === RESOURCE_SCOPE.PUBLIC) return t('Public')
  if (normalizedId <= 0) return '-'

  if (normalizedScope === RESOURCE_SCOPE.ORGANIZATION) {
    const items = organizationQuery.data?.data?.items
    const organization = Array.isArray(items)
      ? items.find((item) => item.id === normalizedId)
      : undefined
    return organization
      ? getTenantDisplayName(organization)
      : t('Organization #{{id}}', { id: normalizedId })
  }
  if (normalizedScope === RESOURCE_SCOPE.TEAM) {
    const items = teamQuery.data?.data?.items
    const team = Array.isArray(items)
      ? items.find((item) => item.id === normalizedId)
      : undefined
    return team
      ? getTenantDisplayName(team)
      : t('Team #{{id}}', { id: normalizedId })
  }
  const items = projectQuery.data?.data?.items
  const project = Array.isArray(items)
    ? items.find((item) => item.id === normalizedId)
    : undefined
  return project
    ? getTenantDisplayName(project)
    : t('Project #{{id}}', { id: normalizedId })
}
