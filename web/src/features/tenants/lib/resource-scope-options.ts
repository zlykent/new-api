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
import { useCallback, useEffect, useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { ROLE } from '@/lib/roles'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

import { getOrganizations, getProjects, getTeams } from '../api'
import { ORGANIZATION_ROLE, TENANT_ROLE } from '../constants'
import type {
  JSONObject,
  Organization,
  Project,
  ResourceScopeType,
  TeamResponse,
} from '../types'
import { fetchAllPages } from './fetch-all-pages'
import {
  RESOURCE_SCOPE,
  normalizeOwnerId,
  normalizeResourceScope,
} from './resource-scope'
import { getTenantDisplayName } from './tenant-display'

export type ScopeOwnerOption = {
  value: string
  label: string
}

export type ResourceScopeTarget = {
  scope: ResourceScopeType
  ownerId: number
  // 归属数据尚未加载完成时保持待定，避免在确认管理范围前按公共归属保存。
  isPending: boolean
  // 目标实体上保存的自有按模型自定义参数，关键为模型名。
  ownModelCustomParams?: JSONObject
}

export type ManagedOrganization = {
  id: number
  label: string
}

export type DefaultResourceScope = {
  scope: ResourceScopeType
  ownerId: number
}

const MANAGEABLE_TEAM_ROLES = new Set<string>([
  TENANT_ROLE.ORGANIZATION_ADMIN,
  TENANT_ROLE.TEAM_OWNER,
  TENANT_ROLE.TEAM_ADMIN,
])
const MANAGEABLE_PROJECT_ROLES = new Set<string>([
  TENANT_ROLE.ORGANIZATION_ADMIN,
  TENANT_ROLE.TEAM_OWNER,
  TENANT_ROLE.TEAM_ADMIN,
  TENANT_ROLE.PROJECT_OWNER,
  TENANT_ROLE.PROJECT_ADMIN,
])

// useIsGlobalAdmin 判断当前登录用户是否为全局管理员。
export function useIsGlobalAdmin(): boolean {
  return useAuthStore((state) => (state.auth.user?.role ?? 0) >= ROLE.ADMIN)
}

// useManagedOrganization 返回当前用户作为组织管理员管理的所属组织。
// 一个用户至多归属一个组织，组织管理员只有一个可管理的组织。
export function useManagedOrganization(): ManagedOrganization | null {
  const organization = useAuthStore(
    (state) => state.auth.user?.organization ?? null
  )
  return useMemo(() => {
    if (!organization || organization.role !== ORGANIZATION_ROLE.ADMIN) {
      return null
    }
    const id = Number(organization.id)
    if (!Number.isFinite(id) || id <= 0) return null
    return { id: Math.trunc(id), label: getTenantDisplayName(organization) }
  }, [organization])
}

// useDefaultResourceScope 为非全局管理员选择可用的默认归属范围，全局管理员默认公共。
// 组织管理员默认归属直接绑定自己管理的组织，无需手动选择。
export function useDefaultResourceScope(): DefaultResourceScope {
  const isAdmin = useIsGlobalAdmin()
  const managedOrganization = useManagedOrganization()
  const organizationData = useOrganizationScopeData(!isAdmin)
  const teamData = useTeamScopeData(!isAdmin)
  const projectData = useProjectScopeData(!isAdmin)
  let scope: ResourceScopeType = RESOURCE_SCOPE.PUBLIC
  let ownerId = 0
  if (!isAdmin) {
    if (managedOrganization) {
      scope = RESOURCE_SCOPE.ORGANIZATION
      ownerId = managedOrganization.id
    } else if (organizationData.options.length > 0) {
      scope = RESOURCE_SCOPE.ORGANIZATION
    } else if (teamData.options.length > 0) {
      scope = RESOURCE_SCOPE.TEAM
    } else if (projectData.options.length > 0) {
      scope = RESOURCE_SCOPE.PROJECT
    }
  }
  return useMemo(() => ({ scope, ownerId }), [scope, ownerId])
}

// useDefaultResourceScopeTarget 在默认归属范围的基础上解析用户可管理的最近实体，
// 依次优先组织管理员、可管理团队、可管理项目；无管理范围时回落公共归属。
export function useDefaultResourceScopeTarget(): ResourceScopeTarget {
  const isAdmin = useIsGlobalAdmin()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const organizationData = useOrganizationScopeData(!isAdmin)
  const teamData = useTeamScopeData(!isAdmin)
  const projectData = useProjectScopeData(!isAdmin)

  let scope: ResourceScopeType = RESOURCE_SCOPE.PUBLIC
  let ownerId = 0
  let ownModelCustomParams: JSONObject | undefined
  if (!isAdmin) {
    const organization = organizationData.organizations.find(
      (item) => item.my_role === ORGANIZATION_ROLE.ADMIN
    )
    const team = teamData.teams.find(
      (item) =>
        (userId !== undefined && item.owner_id === userId) ||
        MANAGEABLE_TEAM_ROLES.has(item.my_role ?? '')
    )
    const project = projectData.projects.find(
      (item) =>
        (userId !== undefined && item.owner_id === userId) ||
        MANAGEABLE_PROJECT_ROLES.has(item.my_role ?? '')
    )
    if (organization) {
      scope = RESOURCE_SCOPE.ORGANIZATION
      ownerId = organization.id
      ownModelCustomParams = organization.own_model_custom_params
    } else if (team) {
      scope = RESOURCE_SCOPE.TEAM
      ownerId = team.id
      ownModelCustomParams = team.own_model_custom_params
    } else if (project) {
      scope = RESOURCE_SCOPE.PROJECT
      ownerId = project.id
      ownModelCustomParams = project.own_model_custom_params
    }
  }
  // 组织列表未返回前无法确定最终目标；已确定目标后只需等待优先级更高或同级的后续查询。
  const isPending =
    !isAdmin &&
    (organizationData.isPending ||
      (scope === RESOURCE_SCOPE.PUBLIC &&
        (teamData.isPending || projectData.isPending)))
  return useMemo(
    () => ({ scope, ownerId, isPending, ownModelCustomParams }),
    [scope, ownerId, isPending, ownModelCustomParams]
  )
}

// useTenantScopeManageChecker 返回判定当前用户是否可管理指定归属实体的函数，
// 与后端 TenantScopeMembership.CanManage 对齐：全局管理员仅管理组织归属，
// 组织管理员可管理本组织及下属团队、项目，团队管理员/所有者可管理本团队及下属项目，
// 项目管理员/所有者可管理本项目。团队与项目归属属于组织内部资源，全局管理员不参与管理；
// 公共归属恒为 false，由调用方按超级管理员规则判定。
export function useTenantScopeManageChecker(): (
  scope: string | null | undefined,
  ownerId: number | null | undefined
) => boolean {
  const isAdmin = useIsGlobalAdmin()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const roles = useAuthStore((state) => state.auth.user?.roles)
  const tenantManager = useAuthStore(
    (state) => state.auth.user?.permissions?.tenant_manager === true
  )
  const hasTenantRoles = useAuthStore(
    (state) => (state.auth.user?.roles?.length ?? 0) > 0
  )
  const managedOrganization = useManagedOrganization()
  // 无租户管理身份时不请求归属列表，避免普通用户产生多余接口调用。
  const tenantAccessEnabled =
    !isAdmin &&
    (tenantManager || hasTenantRoles || managedOrganization !== null)
  const organizationData = useOrganizationScopeData(tenantAccessEnabled)
  const teamData = useTeamScopeData(tenantAccessEnabled)
  const projectData = useProjectScopeData(tenantAccessEnabled)
  const managedScopes = useMemo(() => {
    if (isAdmin) return null
    const managedOrganizations = new Set<number>()
    if (managedOrganization) managedOrganizations.add(managedOrganization.id)
    for (const organization of organizationData.organizations) {
      if (organization.my_role === ORGANIZATION_ROLE.ADMIN) {
        managedOrganizations.add(organization.id)
      }
    }
    const managedTeams = new Set<number>()
    for (const team of teamData.teams) {
      if (
        (userId !== undefined && team.owner_id === userId) ||
        MANAGEABLE_TEAM_ROLES.has(team.my_role ?? '')
      ) {
        managedTeams.add(team.id)
      }
    }
    const managedProjects = new Set<number>()
    for (const project of projectData.projects) {
      if (
        (userId !== undefined && project.owner_id === userId) ||
        MANAGEABLE_PROJECT_ROLES.has(project.my_role ?? '')
      ) {
        managedProjects.add(project.id)
      }
    }
    for (const role of roles ?? []) {
      if (role.resource_id <= 0) continue
      const roleScope = normalizeResourceScope(role.scope)
      if (
        roleScope === RESOURCE_SCOPE.ORGANIZATION &&
        role.role === TENANT_ROLE.ORGANIZATION_ADMIN
      ) {
        managedOrganizations.add(role.resource_id)
      } else if (
        roleScope === RESOURCE_SCOPE.TEAM &&
        MANAGEABLE_TEAM_ROLES.has(role.role)
      ) {
        managedTeams.add(role.resource_id)
      } else if (
        roleScope === RESOURCE_SCOPE.PROJECT &&
        MANAGEABLE_PROJECT_ROLES.has(role.role)
      ) {
        managedProjects.add(role.resource_id)
      }
    }
    return { managedOrganizations, managedTeams, managedProjects }
  }, [
    isAdmin,
    userId,
    roles,
    managedOrganization,
    organizationData.organizations,
    teamData.teams,
    projectData.projects,
  ])

  return useCallback(
    (scope, ownerId) => {
      const normalizedScope = normalizeResourceScope(scope)
      if (normalizedScope === RESOURCE_SCOPE.PUBLIC) return false
      const normalizedId = normalizeOwnerId(normalizedScope, ownerId)
      if (normalizedId <= 0) return false
      if (!managedScopes) return normalizedScope === RESOURCE_SCOPE.ORGANIZATION
      if (normalizedScope === RESOURCE_SCOPE.ORGANIZATION) {
        return managedScopes.managedOrganizations.has(normalizedId)
      }
      if (normalizedScope === RESOURCE_SCOPE.TEAM) {
        return managedScopes.managedTeams.has(normalizedId)
      }
      return managedScopes.managedProjects.has(normalizedId)
    },
    [managedScopes]
  )
}

// useApplyDefaultResourceScope 在新建资源表单中应用异步解析出的默认归属范围，
// 仅在当前仍为公共默认值时替换，避免覆盖用户手动选择。
export function useApplyDefaultResourceScope(options: {
  active: boolean
  defaultScope: ResourceScopeType
  defaultOwnerId?: number
  scope: string | null | undefined
  onApply: (scope: ResourceScopeType, ownerId: number) => void
}) {
  const { active, defaultOwnerId = 0, defaultScope, scope, onApply } = options
  useEffect(() => {
    if (!active) return
    if (defaultScope === RESOURCE_SCOPE.PUBLIC) return
    if (normalizeResourceScope(scope) !== RESOURCE_SCOPE.PUBLIC) return
    onApply(defaultScope, defaultOwnerId)
  }, [active, defaultOwnerId, defaultScope, onApply, scope])
}

function toOwnerOptions(
  items: { id: number; label: string }[]
): ScopeOwnerOption[] {
  return items.map((item) => ({ value: String(item.id), label: item.label }))
}

// useOrganizationScopeData 加载可见组织，并仅保留当前用户可管理的组织选项。
export function useOrganizationScopeData(enabled = true) {
  const isAdmin = useIsGlobalAdmin()
  const { data, isPending } = useQuery({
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
  return { organizations, options, isPending: enabled && isPending }
}

// useTeamScopeData 加载可见团队选项。
export function useTeamScopeData(enabled = true) {
  const { data, isPending } = useQuery({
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
  return { teams, options, isPending: enabled && isPending }
}

// useProjectScopeData 加载可见项目选项。
export function useProjectScopeData(enabled = true) {
  const { data, isPending } = useQuery({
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
  return { projects, options, isPending: enabled && isPending }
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
